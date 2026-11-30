// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/apiclient"
	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/cliout"
	"github.com/code2rich/rigdepot/internal/desired"
	"github.com/code2rich/rigdepot/internal/envmap"
	"github.com/code2rich/rigdepot/internal/i18n"
	"github.com/code2rich/rigdepot/internal/i18n/msg"
	"github.com/code2rich/rigdepot/internal/localconfig"
	"github.com/code2rich/rigdepot/internal/sync"
)

func init() {
	register("", newEnvCmd)
	register("env", newEnvListCmd)
	register("env", newEnvShowCmd)
}

// newEnvCmd: rgd env, the person's environment map: the environments, servers and databases
// they get and what the AI can do with each. Signed in to a server, it is what the server says
// (GET /me/envmap); otherwise, or with --repo, it is worked out from the repository the way a
// sync works out the map skill (sync.MapEntries, envmap.Resolve). Either way it never shows
// more than the skill: no secret, and no way in to what the AI must not connect to.
func newEnvCmd(a *app) *cobra.Command {
	return a.group("env", a.p.T(msg.EnvShort))
}

// newEnvListCmd: rgd env list [--tier <tier>]. Exit codes: those of reading the source (2
// without one or with a bad --tier, 6, 7, 8, 1); 0 otherwise, an empty map included.
func newEnvListCmd(a *app) *cobra.Command {
	var src sourceFlags
	var tier string
	cmd := &cobra.Command{
		Use:   "list",
		Short: a.p.T(msg.EnvListShort),
		Args:  a.noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if tier != "" && !resource.Tier(tier).Valid() {
				return a.usageError("bad_tier", a.p.T(msg.EnvBadTier, i18n.V("value", tier), i18n.V("tiers", tierList())), cmd.CommandPath())
			}
			m, err := a.envMap(cmd.Context(), src, cmd.CommandPath())
			if err != nil {
				return err
			}
			doc := m.doc.only(tier)
			return a.out.Result(cliout.Schema("envs", 1), doc, func(w io.Writer) error {
				return a.writeEnvList(w, m, doc)
			})
		},
	}
	a.addSourceFlags(cmd, &src)
	cmd.Flags().StringVar(&tier, "tier", "", a.p.T(msg.FlagEnvTier, i18n.V("tiers", tierList())))
	return cmd
}

// newEnvShowCmd: rgd env show <code>, one environment (with its servers and databases), server
// or database. Exit codes: those of list; 2 when the map holds nothing with that code.
func newEnvShowCmd(a *app) *cobra.Command {
	var src sourceFlags
	cmd := &cobra.Command{
		Use:   "show <code>",
		Short: a.p.T(msg.EnvShowShort),
		Args:  a.exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.envMap(cmd.Context(), src, cmd.CommandPath())
			if err != nil {
				return err
			}
			doc, ok := m.doc.show(args[0])
			if !ok {
				e := cliout.Fail(cliout.ExitUsage, "no_such_resource", a.p.T(msg.EnvNoSuch, i18n.V("resource", args[0])))
				e.Hint = a.excludedHint(m, args[0])
				return e
			}
			return a.out.Result(cliout.Schema("env", 1), doc, func(w io.Writer) error {
				return a.writeEnvShow(w, m, doc)
			})
		},
	}
	a.addSourceFlags(cmd, &src)
	return cmd
}

func tierList() string {
	var s []string
	for _, t := range resource.Tiers() {
		s = append(s, string(t))
	}
	return strings.Join(s, ", ")
}

// envsDoc is the JSON output of rgd env list (schema rgd.envs/v1), and the map both commands
// work from. The entries are those of GET /me/envmap, with the names written the way this
// program's documents write them.
type envsDoc struct {
	Source *sourceDoc `json:"source"`
	// Tier is the --tier the list was narrowed to; absent without one.
	Tier      string             `json:"tier,omitempty"`
	Envs      []envEntryDoc      `json:"envs"`
	Servers   []serverEntryDoc   `json:"servers"`
	Databases []databaseEntryDoc `json:"databases"`
	// Failed are environments, servers and databases of the repository that could not be read;
	// always empty from a server.
	Failed []failedDoc `json:"failed"`
}

// envShowDoc is the JSON output of rgd env show (schema rgd.env/v1): the entry under the key of
// its kind, and for an environment its servers and databases.
type envShowDoc struct {
	Source    *sourceDoc          `json:"source"`
	Kind      string              `json:"kind"`
	Env       *envEntryDoc        `json:"env,omitempty"`
	Server    *serverEntryDoc     `json:"server,omitempty"`
	Database  *databaseEntryDoc   `json:"database,omitempty"`
	Servers   *[]serverEntryDoc   `json:"servers,omitempty"`
	Databases *[]databaseEntryDoc `json:"databases,omitempty"`
}

// envAccessDoc is what the person can do with an entry (EnvMyAccess in the API).
type envAccessDoc struct {
	// State is allowed, needs_secret, no_channel, not_granted or forbidden.
	State string `json:"state"`
	// Level is read, write or exec, with allowed and needs_secret.
	Level          string   `json:"level,omitempty"`
	MissingSecrets []string `json:"missingSecrets,omitempty"`
}

type envLinkDoc struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type envAccountDoc struct {
	Name string `json:"name"`
	User string `json:"user"`
}

type envDependDoc struct {
	Env  string `json:"env,omitempty"`
	Name string `json:"name,omitempty"`
	URL  string `json:"url,omitempty"`
	Note string `json:"note,omitempty"`
}

type envEntryDoc struct {
	Code     string          `json:"code"`
	Name     string          `json:"name"`
	Summary  string          `json:"summary,omitempty"`
	Scope    string          `json:"scope,omitempty"`
	Tier     string          `json:"tier"`
	URLs     []envLinkDoc    `json:"urls"`
	Accounts []envAccountDoc `json:"accounts"`
	Depends  []envDependDoc  `json:"depends"`
	Rules    []string        `json:"rules"`
	MyAccess envAccessDoc    `json:"myAccess"`
}

type serverLoginDoc struct {
	Method string `json:"method"`
	User   string `json:"user,omitempty"`
}

type envPathDoc struct {
	Path string `json:"path"`
	Note string `json:"note,omitempty"`
}

type serverAccessDoc struct {
	Level string   `json:"level,omitempty"`
	Allow []string `json:"allow,omitempty"`
}

type serverEntryDoc struct {
	Code     string           `json:"code"`
	Name     string           `json:"name"`
	Summary  string           `json:"summary,omitempty"`
	Scope    string           `json:"scope,omitempty"`
	Env      string           `json:"env"`
	Tier     string           `json:"tier"`
	Host     string           `json:"host"`
	OS       string           `json:"os,omitempty"`
	Role     string           `json:"role,omitempty"`
	Via      string           `json:"via,omitempty"`
	Login    *serverLoginDoc  `json:"login,omitempty"`
	Paths    []envPathDoc     `json:"paths"`
	Access   *serverAccessDoc `json:"access,omitempty"`
	MyAccess envAccessDoc     `json:"myAccess"`
}

type databaseAccountDoc struct {
	User string `json:"user"`
	// AI is false for an account the file marks ai: false, which only people use.
	AI bool `json:"ai"`
}

type databaseAccountsDoc struct {
	Read  *databaseAccountDoc `json:"read,omitempty"`
	Write *databaseAccountDoc `json:"write,omitempty"`
}

type databaseAccessDoc struct {
	Level   string `json:"level,omitempty"`
	MaxRows int    `json:"maxRows,omitempty"`
	Timeout string `json:"timeout,omitempty"`
}

type databaseEntryDoc struct {
	Code     string               `json:"code"`
	Name     string               `json:"name"`
	Summary  string               `json:"summary,omitempty"`
	Scope    string               `json:"scope,omitempty"`
	Env      string               `json:"env"`
	Tier     string               `json:"tier"`
	Engine   string               `json:"engine"`
	Version  string               `json:"version,omitempty"`
	Host     string               `json:"host,omitempty"`
	Port     int                  `json:"port,omitempty"`
	Database string               `json:"database,omitempty"`
	Via      string               `json:"via,omitempty"`
	Accounts *databaseAccountsDoc `json:"accounts,omitempty"`
	Notes    []string             `json:"notes"`
	Access   *databaseAccessDoc   `json:"access,omitempty"`
	// Channels are the codes of the MCP servers that reach the database for the AI.
	Channels []string     `json:"channels"`
	MyAccess envAccessDoc `json:"myAccess"`
}

// envView is the map as read, with what the human output needs besides the document.
type envView struct {
	doc envsDoc
	// fromRepo: worked out from a repository, which cannot know the person's secrets.
	fromRepo bool
	// excluded are the environments, servers and databases of the repository that belong to a
	// product not chosen, by code, with the product.
	excluded map[string]string
}

// envMap reads the person's environment map. The source is decided as for a sync
// (resolveSource): --repo, then the server this computer is signed in to, then repo.url.
func (a *app) envMap(ctx context.Context, f sourceFlags, path string) (*envView, error) {
	l, err := a.local()
	if err != nil {
		return nil, err
	}
	if f.repo == "" {
		if server := l.cfg.String(localconfig.KeyServer); server != "" {
			creds, client, err := a.signedIn(l.cfg, server)
			switch {
			case err == nil:
				return a.envMapFromServer(ctx, creds.Server, client)
			case !errors.Is(err, errNotSignedIn):
				return nil, err
			case l.cfg.String(localconfig.KeyRepoURL) == "":
				return nil, a.notSignedInError(server)
			}
		}
	}
	src, products, err := l.source(f)
	if errors.Is(err, errNoSource) {
		return nil, a.noSourceError(path)
	}
	if err != nil {
		return nil, err
	}
	sel, err := desired.ReadSelection(l.data)
	if err != nil {
		return nil, a.stateError(err)
	}
	repo, ds, err := a.readRepo(ctx, l, src)
	if err != nil {
		return nil, err
	}
	st := desired.FromRepo(repo, ds, desired.Filter{Products: products, Selection: sel})
	return envMapFromState(st)
}

// envMapFromServer is the map as the server gives it.
func (a *app) envMapFromServer(ctx context.Context, server string, client apiclient.ClientWithResponsesInterface) (*envView, error) {
	resp, err := client.GetMyEnvMapWithResponse(ctx)
	if err == nil {
		err = apiclient.Check(resp.HTTPResponse, resp.Body)
	}
	if err == nil && resp.JSON200 == nil {
		err = errors.New("the answer is not an environment map")
	}
	if err != nil {
		return nil, a.envServerError(server, err)
	}
	return &envView{doc: envsFromAPI(server, resp.JSON200)}, nil
}

// envServerError tells why the server's map could not be had.
func (a *app) envServerError(server string, err error) error {
	where, detail := i18n.V("address", server), i18n.V("detail", err.Error())
	var ae *apiclient.Error
	var e *cliout.Error
	switch {
	case errors.Is(err, context.Canceled):
		return err
	case apiclient.Unreachable(err):
		e = cliout.Fail(cliout.ExitUnreachable, "server_unreachable", a.p.T(msg.EnvServerUnreachable, where, detail))
	case errors.As(err, &ae) && ae.Status == http.StatusUnauthorized:
		e = cliout.Fail(cliout.ExitAuth, "signed_out", a.p.T(msg.RemoteSignedOut, where, detail))
		e.Hint = a.p.T(msg.RemoteSignedOutHint)
	case errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusNotImplemented):
		// A server older than the environment map.
		e = cliout.Fail(cliout.ExitFailure, "server_failed", a.p.T(msg.EnvServerFailed, where, detail))
		e.Hint = a.p.T(msg.EnvServerTooOld)
	default:
		e = cliout.Fail(cliout.ExitFailure, "server_failed", a.p.T(msg.EnvServerFailed, where, detail))
	}
	e.Err = err
	return e
}

// envMapFromState works the map out from a desired state read from a repository, the way a sync
// renders the map skill from it.
func envMapFromState(st *desired.State) (*envView, error) {
	v := &envView{fromRepo: true, excluded: map[string]string{}, doc: envsDoc{Source: newSourceDoc(st.Source),
		Envs: []envEntryDoc{}, Servers: []serverEntryDoc{}, Databases: []databaseEntryDoc{}, Failed: []failedDoc{}}}
	for _, ex := range st.Excluded {
		if isMapKind(ex.Ref.Kind) && ex.Reason == desired.ExcludedProduct {
			p, _ := ex.Meta.Scope.Product()
			v.excluded[ex.Ref.Code] = p
		}
	}
	for _, f := range st.Failed {
		if isMapKind(f.Ref.Kind) {
			fd := failedDoc{Resource: f.Ref.Code, Path: f.Path, Issues: []string{}}
			for _, is := range f.Issues {
				fd.Issues = append(fd.Issues, is.Code)
			}
			v.doc.Failed = append(v.doc.Failed, fd)
		}
	}
	// An entry that could not be read is listed under failed; the rest is still shown.
	entries, _ := sync.MapEntries(st)
	if len(entries) == 0 {
		return v, nil
	}
	resolved, err := envmap.Resolve(entries)
	if err != nil {
		return nil, err
	}
	for _, r := range resolved {
		scope := ""
		if res, ok := st.Lookup(r.Entry.Code); ok {
			scope = string(res.Meta.Scope)
		}
		access := accessDoc(r.Access)
		tier := tierOf(r.Tier)
		switch e := r.Entry; {
		case e.Env != nil:
			v.doc.Envs = append(v.doc.Envs, envDoc(e.MapEntry, scope, tier, access))
		case e.Server != nil:
			v.doc.Servers = append(v.doc.Servers, serverDoc(e.MapEntry, scope, tier, access))
		case e.Database != nil:
			v.doc.Databases = append(v.doc.Databases, databaseDoc(e, scope, tier, access))
		}
	}
	v.doc.sort()
	return v, nil
}

func isMapKind(k string) bool {
	return k == resource.KindEnv || k == resource.KindServer || k == resource.KindDatabase
}

// tierOf is the tier as the map shows it: one nothing says is treated as production, and said to
// be (as GET /me/envmap does).
func tierOf(t resource.Tier) string {
	if !t.Valid() {
		return string(resource.TierProd)
	}
	return string(t)
}

func accessDoc(a envmap.Access) envAccessDoc {
	out := envAccessDoc{State: string(a.State)}
	if a.State == envmap.StateAllowed || a.State == envmap.StateNeedsSecret {
		out.Level = string(a.Level)
	}
	if a.State == envmap.StateNeedsSecret {
		out.MissingSecrets = slices.Clone(a.MissingSecrets)
	}
	return out
}

func envDoc(e kind.MapEntry, scope, tier string, access envAccessDoc) envEntryDoc {
	out := envEntryDoc{Code: e.Code, Name: e.Name, Summary: e.Summary, Scope: scope, Tier: tier, URLs: []envLinkDoc{},
		Accounts: []envAccountDoc{}, Depends: []envDependDoc{}, Rules: slices.Clone(e.Env.Rules), MyAccess: access}
	if out.Rules == nil {
		out.Rules = []string{}
	}
	for _, u := range e.Env.URLs {
		out.URLs = append(out.URLs, envLinkDoc{Name: u.Name, URL: u.URL})
	}
	for _, ac := range e.Env.Accounts {
		out.Accounts = append(out.Accounts, envAccountDoc{Name: ac.Name, User: ac.User})
	}
	for _, d := range e.Env.Depends {
		out.Depends = append(out.Depends, envDependDoc{Env: d.Env, Name: d.Name, URL: d.URL, Note: d.Note})
	}
	return out
}

func serverDoc(e kind.MapEntry, scope, tier string, access envAccessDoc) serverEntryDoc {
	s := e.Server
	out := serverEntryDoc{Code: e.Code, Name: e.Name, Summary: e.Summary, Scope: scope, Env: s.Env, Tier: tier, Host: s.Host,
		OS: s.OS, Role: s.Role, Via: s.Via, Paths: []envPathDoc{}, MyAccess: access}
	if s.Login.Method != "" {
		out.Login = &serverLoginDoc{Method: s.Login.Method, User: s.Login.User}
	}
	for _, p := range s.Paths {
		out.Paths = append(out.Paths, envPathDoc{Path: p.Path, Note: p.Note})
	}
	if s.Access.Level != "" || len(s.Access.Allow) > 0 {
		out.Access = &serverAccessDoc{Level: string(s.Access.Level), Allow: slices.Clone(s.Access.Allow)}
	}
	return out
}

func databaseDoc(e envmap.Entry, scope, tier string, access envAccessDoc) databaseEntryDoc {
	d := e.Database
	out := databaseEntryDoc{Code: e.Code, Name: e.Name, Summary: e.Summary, Scope: scope, Env: d.Env, Tier: tier, Engine: d.Engine,
		Version: d.Version, Host: d.Host, Port: d.Port, Database: d.Database, Via: d.Via, Notes: slices.Clone(d.Notes),
		Channels: slices.Sorted(slices.Values(e.Channels)), MyAccess: access}
	if out.Notes == nil {
		out.Notes = []string{}
	}
	if out.Channels == nil {
		out.Channels = []string{}
	}
	out.Channels = slices.Compact(out.Channels)
	if d.Read != nil || d.Write != nil {
		out.Accounts = &databaseAccountsDoc{}
		if d.Read != nil {
			out.Accounts.Read = &databaseAccountDoc{User: d.Read.User, AI: !d.Read.NoAI}
		}
		if d.Write != nil {
			out.Accounts.Write = &databaseAccountDoc{User: d.Write.User, AI: !d.Write.NoAI}
		}
	}
	if d.Access.Level != "" || d.Access.MaxRows > 0 || d.Access.Timeout > 0 {
		out.Access = &databaseAccessDoc{Level: string(d.Access.Level), MaxRows: d.Access.MaxRows}
		if d.Access.Timeout > 0 {
			out.Access.Timeout = durationText(d.Access.Timeout)
		}
	}
	return out
}

// durationText writes a duration the way the repository and the server do: a whole number of the
// largest unit that divides it, "2m", "30s", "1500ms".
func durationText(d time.Duration) string {
	for _, u := range []struct {
		unit time.Duration
		name string
	}{{time.Hour, "h"}, {time.Minute, "m"}, {time.Second, "s"}} {
		if d%u.unit == 0 {
			return fmt.Sprintf("%d%s", d/u.unit, u.name)
		}
	}
	return fmt.Sprintf("%dms", max(d/time.Millisecond, 1))
}

// envsFromAPI is the server's answer as this program's document.
func envsFromAPI(server string, m *apiclient.EnvMap) envsDoc {
	out := envsDoc{Source: &sourceDoc{Type: desired.SourceServer, URL: server}, Envs: []envEntryDoc{}, Servers: []serverEntryDoc{},
		Databases: []databaseEntryDoc{}, Failed: []failedDoc{}}
	for _, e := range m.Envs {
		d := envEntryDoc{Code: e.Code, Name: e.Name, Summary: deref(e.Summary), Scope: e.Scope, Tier: tierOf(resource.Tier(e.Tier)),
			URLs: []envLinkDoc{}, Accounts: []envAccountDoc{}, Depends: []envDependDoc{}, Rules: slices.Clone(e.Rules),
			MyAccess: accessFromAPI(e.MyAccess)}
		if d.Rules == nil {
			d.Rules = []string{}
		}
		for _, u := range e.Urls {
			d.URLs = append(d.URLs, envLinkDoc{Name: u.Name, URL: u.Url})
		}
		for _, ac := range e.Accounts {
			d.Accounts = append(d.Accounts, envAccountDoc{Name: ac.Name, User: ac.User})
		}
		for _, dep := range e.Depends {
			d.Depends = append(d.Depends, envDependDoc{Env: deref(dep.Env), Name: deref(dep.Name), URL: deref(dep.Url), Note: deref(dep.Note)})
		}
		out.Envs = append(out.Envs, d)
	}
	for _, s := range m.Servers {
		d := serverEntryDoc{Code: s.Code, Name: s.Name, Summary: deref(s.Summary), Scope: s.Scope, Env: s.Env, Tier: tierOf(resource.Tier(s.Tier)),
			Host: s.Host, Role: deref(s.Role), Via: deref(s.Via), Paths: []envPathDoc{}, MyAccess: accessFromAPI(s.MyAccess)}
		if s.Os != nil {
			d.OS = string(*s.Os)
		}
		if s.Login != nil {
			d.Login = &serverLoginDoc{Method: string(s.Login.Method), User: deref(s.Login.User)}
		}
		for _, p := range s.Paths {
			d.Paths = append(d.Paths, envPathDoc{Path: p.Path, Note: deref(p.Note)})
		}
		if s.Access != nil {
			d.Access = &serverAccessDoc{}
			if s.Access.Level != nil {
				d.Access.Level = string(*s.Access.Level)
			}
			if s.Access.Allow != nil {
				d.Access.Allow = slices.Clone(*s.Access.Allow)
			}
		}
		out.Servers = append(out.Servers, d)
	}
	for _, db := range m.Databases {
		d := databaseEntryDoc{Code: db.Code, Name: db.Name, Summary: deref(db.Summary), Scope: db.Scope, Env: db.Env,
			Tier: tierOf(resource.Tier(db.Tier)), Engine: string(db.Engine), Version: deref(db.Version), Host: deref(db.Host),
			Database: deref(db.Database), Via: deref(db.Via), Notes: slices.Clone(db.Notes), Channels: []string{},
			MyAccess: accessFromAPI(db.MyAccess)}
		if d.Notes == nil {
			d.Notes = []string{}
		}
		if db.Port != nil {
			d.Port = *db.Port
		}
		if a := db.Accounts; a != nil {
			d.Accounts = &databaseAccountsDoc{}
			if a.Read != nil {
				d.Accounts.Read = &databaseAccountDoc{User: a.Read.User, AI: a.Read.Ai}
			}
			if a.Write != nil {
				d.Accounts.Write = &databaseAccountDoc{User: a.Write.User, AI: a.Write.Ai}
			}
		}
		if a := db.Access; a != nil {
			d.Access = &databaseAccessDoc{Timeout: deref(a.Timeout)}
			if a.Level != nil {
				d.Access.Level = string(*a.Level)
			}
			if a.MaxRows != nil {
				d.Access.MaxRows = *a.MaxRows
			}
		}
		for _, ch := range db.Channels {
			d.Channels = append(d.Channels, ch.Code)
		}
		slices.Sort(d.Channels)
		out.Databases = append(out.Databases, d)
	}
	out.sort()
	return out
}

func accessFromAPI(a apiclient.EnvMyAccess) envAccessDoc {
	out := envAccessDoc{State: string(a.State)}
	if a.Level != nil {
		out.Level = string(*a.Level)
	}
	if a.MissingSecrets != nil {
		out.MissingSecrets = slices.Clone(*a.MissingSecrets)
	}
	return out
}

func deref[T ~string](p *T) string {
	if p == nil {
		return ""
	}
	return string(*p)
}

// tierRank orders tiers as the map does: dev, test, staging, prod, then anything else.
func tierRank(t string) int {
	if i := slices.Index(resource.Tiers(), resource.Tier(t)); i >= 0 {
		return i
	}
	return len(resource.Tiers())
}

// sort orders every list by tier, then code.
func (d *envsDoc) sort() {
	slices.SortStableFunc(d.Envs, func(a, b envEntryDoc) int {
		return cmp.Or(cmp.Compare(tierRank(a.Tier), tierRank(b.Tier)), cmp.Compare(a.Code, b.Code))
	})
	slices.SortStableFunc(d.Servers, func(a, b serverEntryDoc) int {
		return cmp.Or(cmp.Compare(tierRank(a.Tier), tierRank(b.Tier)), cmp.Compare(a.Code, b.Code))
	})
	slices.SortStableFunc(d.Databases, func(a, b databaseEntryDoc) int {
		return cmp.Or(cmp.Compare(tierRank(a.Tier), tierRank(b.Tier)), cmp.Compare(a.Code, b.Code))
	})
}

// only returns the map narrowed to one tier; all of it when tier is empty.
func (d envsDoc) only(tier string) envsDoc {
	if tier == "" {
		return d
	}
	out := d
	out.Tier = tier
	out.Envs = slices.DeleteFunc(slices.Clone(d.Envs), func(e envEntryDoc) bool { return e.Tier != tier })
	out.Servers = slices.DeleteFunc(slices.Clone(d.Servers), func(e serverEntryDoc) bool { return e.Tier != tier })
	out.Databases = slices.DeleteFunc(slices.Clone(d.Databases), func(e databaseEntryDoc) bool { return e.Tier != tier })
	return out
}

// show returns the entry with the given code.
func (d envsDoc) show(code string) (envShowDoc, bool) {
	out := envShowDoc{Source: d.Source}
	if i := slices.IndexFunc(d.Envs, func(e envEntryDoc) bool { return e.Code == code }); i >= 0 {
		servers := slices.DeleteFunc(slices.Clone(d.Servers), func(s serverEntryDoc) bool { return s.Env != code })
		databases := slices.DeleteFunc(slices.Clone(d.Databases), func(s databaseEntryDoc) bool { return s.Env != code })
		out.Kind, out.Env, out.Servers, out.Databases = resource.KindEnv, &d.Envs[i], &servers, &databases
		return out, true
	}
	if i := slices.IndexFunc(d.Servers, func(e serverEntryDoc) bool { return e.Code == code }); i >= 0 {
		out.Kind, out.Server = resource.KindServer, &d.Servers[i]
		return out, true
	}
	if i := slices.IndexFunc(d.Databases, func(e databaseEntryDoc) bool { return e.Code == code }); i >= 0 {
		out.Kind, out.Database = resource.KindDatabase, &d.Databases[i]
		return out, true
	}
	return out, false
}

// excludedHint says, for a code the map does not hold, that it belongs to a product not chosen
// and how to choose it; "" otherwise.
func (a *app) excludedHint(m *envView, code string) string {
	if p, ok := m.excluded[code]; ok && p != "" {
		return a.p.T(msg.EnvOtherProduct, i18n.V("resource", code), i18n.V("product", p))
	}
	return a.p.T(msg.EnvNoSuchHint, i18n.V("command", brand.CLI+" env list"))
}

// The human output.

// envGroup is an environment of the list with its servers and databases. env is nil when only
// its servers or databases are in the map.
type envGroup struct {
	code, tier string
	env        *envEntryDoc
	servers    []serverEntryDoc
	databases  []databaseEntryDoc
}

func groupEnvs(d envsDoc) []*envGroup {
	var out []*envGroup
	byCode := map[string]*envGroup{}
	get := func(code, tier string) *envGroup {
		g, ok := byCode[code]
		if !ok {
			g = &envGroup{code: code, tier: tier}
			byCode[code] = g
			out = append(out, g)
		}
		return g
	}
	for i, e := range d.Envs {
		g := get(e.Code, e.Tier)
		g.env = &d.Envs[i]
	}
	for _, s := range d.Servers {
		g := get(s.Env, s.Tier)
		g.servers = append(g.servers, s)
	}
	for _, db := range d.Databases {
		g := get(db.Env, db.Tier)
		g.databases = append(g.databases, db)
	}
	slices.SortStableFunc(out, func(a, b *envGroup) int {
		return cmp.Or(cmp.Compare(tierRank(a.tier), tierRank(b.tier)), cmp.Compare(a.code, b.code))
	})
	return out
}

func (a *app) envTierName(t string) string {
	return a.tierName(resource.Tier(t))
}

// accessText is what the person can do, as people read it. k is the kind of the entry, which
// decides the wording of an access that allows something.
func (a *app) accessText(k string, ac envAccessDoc) string {
	switch envmap.State(ac.State) {
	case envmap.StateAllowed, envmap.StateNeedsSecret:
	case envmap.StateNoChannel:
		return a.p.T(msg.EnvAccessNoChannel)
	case envmap.StateNotGranted:
		return a.p.T(msg.EnvAccessNotGranted)
	default:
		return a.p.T(msg.EnvAccessForbidden)
	}
	key := msg.EnvAccessDatabaseRead
	switch {
	case k == resource.KindServer && ac.Level == string(kind.LevelExec):
		key = msg.EnvAccessServerExec
	case k == resource.KindServer:
		key = msg.EnvAccessServerRead
	case ac.Level == string(kind.LevelWrite):
		key = msg.EnvAccessDatabaseWrite
	}
	text := a.p.T(key)
	if ac.State == string(envmap.StateNeedsSecret) {
		text = a.p.T(msg.EnvAccessNeedsSecret, i18n.V("access", text), i18n.V("secrets", strings.Join(ac.MissingSecrets, ", ")))
	}
	return text
}

// groupAccess is the access of an environment's row: when it allows something, what each of its
// servers and databases with that same access allows; otherwise the environment's own.
func (a *app) groupAccess(g *envGroup) string {
	var own envAccessDoc
	if g.env != nil {
		own = g.env.MyAccess
	} else {
		// Only the environment's servers and databases are in the map: say the most they allow.
		own = envAccessDoc{State: string(envmap.StateForbidden)}
		for _, ac := range g.accesses() {
			if stateRank(ac.State) > stateRank(own.State) {
				own = ac
			}
		}
	}
	if own.State != string(envmap.StateAllowed) && own.State != string(envmap.StateNeedsSecret) {
		return a.accessText("", own)
	}
	var phrases []string
	add := func(k string, ac envAccessDoc) {
		if ac.State == own.State {
			if s := a.accessText(k, ac); !slices.Contains(phrases, s) {
				phrases = append(phrases, s)
			}
		}
	}
	for _, db := range g.databases {
		add(resource.KindDatabase, db.MyAccess)
	}
	for _, s := range g.servers {
		add(resource.KindServer, s.MyAccess)
	}
	if len(phrases) == 0 {
		return a.accessText(resource.KindDatabase, own)
	}
	return strings.Join(phrases, a.p.T(msg.EnvListSeparator))
}

func (g *envGroup) accesses() []envAccessDoc {
	var out []envAccessDoc
	for _, s := range g.servers {
		out = append(out, s.MyAccess)
	}
	for _, db := range g.databases {
		out = append(out, db.MyAccess)
	}
	return out
}

// stateRank orders the states from the least to the most the AI may do (as envmap does).
func stateRank(s string) int {
	return slices.Index([]envmap.State{envmap.StateForbidden, envmap.StateNotGranted, envmap.StateNoChannel,
		envmap.StateNeedsSecret, envmap.StateAllowed}, envmap.State(s))
}

func (a *app) kindName(k string) string {
	if k == resource.KindServer {
		return a.p.T(msg.EnvKindServer)
	}
	if k == resource.KindDatabase {
		return a.p.T(msg.EnvKindDatabase)
	}
	return a.p.T(msg.EnvKindEnv)
}

func (a *app) sourceLine(m *envView) string {
	src := m.doc.Source
	if src.Type == desired.SourceServer {
		return a.p.T(msg.EnvSourceServer, i18n.V("address", src.URL))
	}
	where := a.showPath(src.URL)
	if src.Ref != "" {
		where += " (" + src.Ref + ")"
	}
	return a.p.T(msg.EnvSourceRepo, i18n.V("url", where))
}

func (a *app) writeEnvList(w io.Writer, m *envView, d envsDoc) error {
	var lines []string
	add := func(s string) { lines = append(lines, s) }
	groups := groupEnvs(d)
	add("  " + a.p.T(msg.EnvListEnvs, i18n.Count(len(groups))) + " · " + a.p.T(msg.EnvListServers, i18n.Count(len(d.Servers))) +
		" · " + a.p.T(msg.EnvListDatabases, i18n.Count(len(d.Databases))))
	add("  " + a.sourceLine(m))
	for _, f := range d.Failed {
		add("  ! " + a.p.T(msg.EnvFailed, i18n.V("resource", f.Resource), i18n.V("path", f.Path)))
	}
	if len(groups) == 0 {
		add("")
		switch {
		case d.Tier != "":
			add("  " + a.p.T(msg.EnvListEmptyTier, i18n.V("tier", a.envTierName(d.Tier))))
		default:
			add("  " + a.p.T(msg.EnvListEmpty))
		}
		if hint := a.productsHint(m); hint != "" {
			add("  " + hint)
		}
		return writeLines(w, lines)
	}

	// Columns: the tier and code of each environment, then its name; below it, the kind, code
	// and host of each server and database.
	tierW, codeW, nameW, kindW, childW, hostW := 0, 0, 0, 0, 0, 0
	for _, g := range groups {
		tierW = max(tierW, cliout.DisplayWidth(a.envTierName(g.tier)))
		codeW = max(codeW, cliout.DisplayWidth(g.code))
		if g.env != nil {
			nameW = max(nameW, cliout.DisplayWidth(g.env.Name))
		}
		for _, s := range g.servers {
			kindW, childW, hostW = max(kindW, cliout.DisplayWidth(a.kindName(resource.KindServer))), max(childW, cliout.DisplayWidth(s.Code)), max(hostW, cliout.DisplayWidth(s.Host))
		}
		for _, db := range g.databases {
			kindW, childW, hostW = max(kindW, cliout.DisplayWidth(a.kindName(resource.KindDatabase))), max(childW, cliout.DisplayWidth(db.Code)), max(hostW, cliout.DisplayWidth(db.Host))
		}
	}
	needs := false
	for _, g := range groups {
		add("")
		name := ""
		if g.env != nil {
			name = g.env.Name
		} else {
			name = a.p.T(msg.EnvNotInMap)
		}
		add("  " + cliout.PadRight(a.envTierName(g.tier), tierW) + "  " + cliout.PadRight(g.code, codeW) + "  " +
			cliout.PadRight(name, nameW) + "  " + a.groupAccess(g))
		indent := "  " + strings.Repeat(" ", tierW) + "  "
		child := func(k, code, host string, ac envAccessDoc) {
			needs = needs || ac.State == string(envmap.StateNeedsSecret)
			add(strings.TrimRight(indent+cliout.PadRight(a.kindName(k), kindW)+"  "+cliout.PadRight(code, childW)+"  "+
				cliout.PadRight(host, hostW)+"  "+a.accessText(k, ac), " "))
		}
		for _, s := range g.servers {
			child(resource.KindServer, s.Code, s.Host, s.MyAccess)
		}
		for _, db := range g.databases {
			child(resource.KindDatabase, db.Code, db.Host, db.MyAccess)
		}
	}
	add("")
	if m.fromRepo {
		add("  " + a.p.T(msg.EnvFromRepoNote))
	}
	if needs {
		add("  " + a.p.T(msg.EnvSetSecretHint, i18n.V("command", brand.CLI+" secret set <NAME>")))
	}
	add("  " + a.p.T(msg.EnvListHint, i18n.V("command", brand.CLI+" env show <code>")))
	return writeLines(w, lines)
}

// productsHint says, for a list read from a repository, which products hold environments,
// servers or databases that were left out because they were not chosen.
func (a *app) productsHint(m *envView) string {
	var products []string
	for _, p := range m.excluded {
		if p != "" && !slices.Contains(products, p) {
			products = append(products, p)
		}
	}
	if len(products) == 0 {
		return ""
	}
	slices.Sort(products)
	return a.p.T(msg.EnvOtherProducts, i18n.V("products", strings.Join(products, ", ")), i18n.V("product", products[0]))
}

// field is one row of rgd env show: a label and one or more values, each on its own line.
type field struct {
	label  string
	values []string
}

func (a *app) writeEnvShow(w io.Writer, m *envView, d envShowDoc) error {
	var title, summary string
	var fields []field
	f := func(key string, values ...string) {
		values = slices.DeleteFunc(values, func(s string) bool { return s == "" })
		if len(values) > 0 {
			fields = append(fields, field{a.p.T(key), values})
		}
	}
	tier := func(env, t string) string {
		return a.p.T(msg.EnvInTier, i18n.V("env", env), i18n.V("tier", a.envTierName(t)))
	}
	switch {
	case d.Env != nil:
		e := d.Env
		title, summary = e.Code+"  "+e.Name, e.Summary
		f(msg.EnvFieldKind, a.kindName(resource.KindEnv))
		f(msg.EnvFieldTier, a.envTierName(e.Tier))
		f(msg.EnvFieldScope, e.Scope)
		f(msg.EnvFieldAccess, a.groupAccess(&envGroup{code: e.Code, tier: e.Tier, env: e, servers: *d.Servers, databases: *d.Databases}))
		var urls, accounts, depends []string
		for _, u := range e.URLs {
			urls = append(urls, labelled(u.Name, u.URL))
		}
		for _, ac := range e.Accounts {
			accounts = append(accounts, labelled(ac.Name, ac.User))
		}
		for _, dep := range e.Depends {
			s := dep.Env
			if s == "" {
				s = labelled(dep.Name, dep.URL)
			}
			if dep.Note != "" {
				s += " — " + dep.Note
			}
			depends = append(depends, s)
		}
		f(msg.EnvFieldUrls, urls...)
		f(msg.EnvFieldAccounts, accounts...)
		f(msg.EnvFieldDepends, depends...)
		f(msg.EnvFieldRules, e.Rules...)
		var servers, databases []string
		for _, s := range *d.Servers {
			servers = append(servers, s.Code+"  "+s.Host+"  "+a.accessText(resource.KindServer, s.MyAccess))
		}
		for _, db := range *d.Databases {
			databases = append(databases, db.Code+"  "+db.Host+"  "+a.accessText(resource.KindDatabase, db.MyAccess))
		}
		f(msg.EnvFieldServers, servers...)
		f(msg.EnvFieldDatabases, databases...)
	case d.Server != nil:
		s := d.Server
		title, summary = s.Code+"  "+s.Name, s.Summary
		f(msg.EnvFieldKind, a.kindName(resource.KindServer))
		f(msg.EnvFieldEnv, tier(s.Env, s.Tier))
		f(msg.EnvFieldScope, s.Scope)
		f(msg.EnvFieldHost, s.Host)
		f(msg.EnvFieldOs, s.OS)
		f(msg.EnvFieldRole, s.Role)
		f(msg.EnvFieldVia, s.Via)
		if s.Login != nil {
			f(msg.EnvFieldLogin, strings.Join(slices.DeleteFunc([]string{a.loginName(s.Login.Method), s.Login.User}, func(x string) bool { return x == "" }), " · "))
		}
		var paths []string
		for _, p := range s.Paths {
			paths = append(paths, labelledNote(p.Path, p.Note))
		}
		f(msg.EnvFieldPaths, paths...)
		if s.Access != nil {
			level := s.Access.Level
			if len(s.Access.Allow) > 0 {
				level = strings.TrimPrefix(level+" · "+a.p.T(msg.EnvAllow, i18n.V("commands", strings.Join(s.Access.Allow, ", "))), " · ")
			}
			f(msg.EnvFieldLevel, level)
		}
		f(msg.EnvFieldAccess, a.accessText(resource.KindServer, s.MyAccess))
	case d.Database != nil:
		db := d.Database
		title, summary = db.Code+"  "+db.Name, db.Summary
		f(msg.EnvFieldKind, a.kindName(resource.KindDatabase))
		f(msg.EnvFieldEnv, tier(db.Env, db.Tier))
		f(msg.EnvFieldScope, db.Scope)
		f(msg.EnvFieldEngine, strings.TrimSpace(db.Engine+" "+db.Version))
		host := db.Host
		if host != "" && db.Port > 0 {
			host += ":" + strconv.Itoa(db.Port)
		}
		f(msg.EnvFieldHost, host)
		f(msg.EnvFieldDatabase, db.Database)
		f(msg.EnvFieldVia, db.Via)
		if ac := db.Accounts; ac != nil {
			if ac.Read != nil {
				f(msg.EnvFieldReadAccount, a.accountText(*ac.Read))
			}
			if ac.Write != nil {
				f(msg.EnvFieldWriteAccount, a.accountText(*ac.Write))
			}
		}
		f(msg.EnvFieldChannels, strings.Join(db.Channels, ", "))
		if ac := db.Access; ac != nil {
			parts := []string{ac.Level}
			if ac.MaxRows > 0 {
				parts = append(parts, a.p.T(msg.EnvMaxRows, i18n.V("rows", ac.MaxRows)))
			}
			if ac.Timeout != "" {
				parts = append(parts, a.p.T(msg.EnvTimeout, i18n.V("timeout", ac.Timeout)))
			}
			f(msg.EnvFieldLevel, strings.Join(slices.DeleteFunc(parts, func(x string) bool { return x == "" }), " · "))
		}
		f(msg.EnvFieldAccess, a.accessText(resource.KindDatabase, db.MyAccess))
		f(msg.EnvFieldNotes, db.Notes...)
	}

	lines := []string{"  " + strings.TrimSpace(title)}
	if summary != "" {
		lines = append(lines, "  "+summary)
	}
	lines = append(lines, "")
	width := 0
	for _, fd := range fields {
		width = max(width, cliout.DisplayWidth(fd.label))
	}
	for _, fd := range fields {
		for i, v := range fd.values {
			label := ""
			if i == 0 {
				label = fd.label
			}
			lines = append(lines, "  "+cliout.PadRight(label, width)+"  "+v)
		}
	}
	lines = append(lines, "")
	if !showConnects(d) {
		lines = append(lines, "  "+a.p.T(msg.EnvNoWayIn))
	}
	if m.fromRepo {
		lines = append(lines, "  "+a.p.T(msg.EnvFromRepoNote))
	}
	if showNeedsSecret(d) {
		lines = append(lines, "  "+a.p.T(msg.EnvSetSecretHint, i18n.V("command", brand.CLI+" secret set <NAME>")))
	}
	return writeLines(w, lines)
}

// showConnects reports whether the entry shown is one the map says how to reach.
func showConnects(d envShowDoc) bool {
	var s string
	switch {
	case d.Env != nil:
		s = d.Env.MyAccess.State
	case d.Server != nil:
		s = d.Server.MyAccess.State
	case d.Database != nil:
		s = d.Database.MyAccess.State
	}
	return envmap.State(s) != envmap.StateForbidden && envmap.State(s) != envmap.StateNotGranted
}

func showNeedsSecret(d envShowDoc) bool {
	needs := func(ac envAccessDoc) bool { return ac.State == string(envmap.StateNeedsSecret) }
	switch {
	case d.Server != nil:
		return needs(d.Server.MyAccess)
	case d.Database != nil:
		return needs(d.Database.MyAccess)
	case d.Env != nil:
		return slices.ContainsFunc(*d.Databases, func(db databaseEntryDoc) bool { return needs(db.MyAccess) }) ||
			slices.ContainsFunc(*d.Servers, func(s serverEntryDoc) bool { return needs(s.MyAccess) })
	}
	return false
}

func (a *app) accountText(ac databaseAccountDoc) string {
	if !ac.AI {
		return a.p.T(msg.EnvAccountNoAi, i18n.V("user", ac.User))
	}
	return ac.User
}

func (a *app) loginName(method string) string {
	switch method {
	case kind.LoginSSHKey:
		return a.p.T(msg.EnvLoginSshKey)
	case kind.LoginSSHCert:
		return a.p.T(msg.EnvLoginSshCert)
	case kind.LoginPassword:
		return a.p.T(msg.EnvLoginPassword)
	case kind.LoginNone:
		return a.p.T(msg.EnvLoginNone)
	}
	return method
}

// labelled is "name  value", or the value alone without a name.
func labelled(name, value string) string {
	if name == "" || name == value {
		return value
	}
	return name + "  " + value
}

func labelledNote(value, note string) string {
	if note == "" {
		return value
	}
	return value + " — " + note
}

func writeLines(w io.Writer, lines []string) error {
	for _, ln := range lines {
		if _, err := fmt.Fprintln(w, ln); err != nil {
			return err
		}
	}
	return nil
}
