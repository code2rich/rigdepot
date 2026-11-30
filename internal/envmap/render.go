// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package envmap

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/code2rich/rigdepot/ext/adapter"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/brand"
	"github.com/code2rich/rigdepot/internal/i18n"
	"github.com/code2rich/rigdepot/internal/i18n/msg"
	"github.com/code2rich/rigdepot/locales"
)

// Name is the fixed word of the map's skill: the directory is the prefix followed by it, such
// as rgd-environments.
const Name = "environments"

// Resource is the resource the map is recorded under. It belongs to no resource of the
// repository: like the single entry, it is made from all of them.
var Resource = resource.Ref{Kind: resource.KindEnv, Code: brand.MCPEntry}

// catalog holds the map's texts in every language. They are embedded, so loading them reads no
// file.
var catalog = sync.OnceValues(func() (*i18n.Catalog, error) {
	return i18n.Load(locales.FS, "envmap")
})

// Render writes the environment map of entries as a skill directory named opt.Prefix followed by
// Name: SKILL.md with one row per environment, and references/<environment>.md with the details
// of each. locale is the repository's language (rigdepot.yaml's locale, such as "zh-CN"); a
// language without a translation gets English.
//
// A server or a database whose environment is not in the map still gets a page under its
// environment's code, so the AI knows it is there and what must not be done with it. The map
// holds no secret reference, even where a free-text field of an entry had one, and no way to
// connect by hand.
//
// Render returns ErrEmpty when there are no entries.
func Render(entries []Entry, locale string, opt kind.RenderOptions) (adapter.SkillDir, error) {
	if opt.Prefix == "" {
		return adapter.SkillDir{}, errors.New("envmap: the prefix is missing from the render options")
	}
	resolved, err := Resolve(entries)
	if err != nil {
		return adapter.SkillDir{}, err
	}
	cat, err := catalog()
	if err != nil {
		return adapter.SkillDir{}, err
	}
	w := writer{p: cat.Printer(cat.Match(locale))}
	envs := group(resolved)

	files := []adapter.File{{Path: "SKILL.md", Data: w.skill(opt.Prefix+Name, envs)}}
	for _, e := range envs {
		files = append(files, adapter.File{Path: "references/" + e.code + ".md", Data: w.page(e, envs)})
	}
	return adapter.SkillDir{Resource: Resource, DirName: opt.Prefix + Name, Files: files}, nil
}

// envGroup is one environment of the map with its servers and databases.
type envGroup struct {
	code string
	// self is the environment's own entry; nil when only its servers or databases are in the map.
	self      *Resolved
	tier      resource.Tier
	access    Access
	servers   []Resolved
	databases []Resolved
}

// group puts the servers and databases under their environments, in the order of Resolve: by
// tier, then code.
func group(resolved []Resolved) []*envGroup {
	byCode := map[string]*envGroup{}
	get := func(code string) *envGroup {
		g, ok := byCode[code]
		if !ok {
			g = &envGroup{code: code}
			byCode[code] = g
		}
		return g
	}
	for i, r := range resolved {
		switch {
		case r.Entry.Env != nil:
			g := get(r.Entry.Code)
			g.self, g.tier, g.access = &resolved[i], r.Tier, r.Access
		case r.Entry.Server != nil:
			g := get(r.Entry.Server.Env)
			g.servers = append(g.servers, r)
		case r.Entry.Database != nil:
			g := get(r.Entry.Database.Env)
			g.databases = append(g.databases, r)
		}
	}
	out := make([]*envGroup, 0, len(byCode))
	for _, g := range byCode {
		if g.self == nil {
			// The environment is not in the map: Resolve gave its servers and databases
			// one tier.
			var children []Access
			for _, r := range slices.Concat(g.servers, g.databases) {
				g.tier = r.Tier
				children = append(children, r.Access)
			}
			g.access = envAccess(g.tier, children)
		}
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b *envGroup) int {
		return cmp.Or(cmp.Compare(tierRank(a.tier), tierRank(b.tier)), cmp.Compare(a.code, b.code))
	})
	return out
}

// writer writes the map's Markdown in one language.
type writer struct {
	p *i18n.Printer
}

func (w writer) skill(name string, envs []*envGroup) []byte {
	var b bytes.Buffer
	b.WriteString("---\nname: " + quote(name) + "\ndescription: " + quote(w.p.T(msg.EnvmapDescription)) + "\n---\n\n")
	b.WriteString("# " + w.p.T(msg.EnvmapTitle) + "\n\n")
	b.WriteString("| " + w.p.T(msg.EnvmapTableEnv) + " | " + w.p.T(msg.EnvmapTableTier) + " | " + w.p.T(msg.EnvmapTableSummary) + " | " + w.p.T(msg.EnvmapTableAccess) + " |\n")
	b.WriteString("| --- | --- | --- | --- |\n")
	for _, e := range envs {
		title := "[" + e.code + "](references/" + e.code + ".md)"
		summary := ""
		if e.self != nil {
			if name := w.text(e.self.Entry.Name); name != "" && name != e.code {
				title += " " + cell(name)
			}
			summary = cell(w.text(e.self.Entry.Summary))
		}
		if summary == "" {
			summary = "—"
		}
		b.WriteString("| " + title + " | " + w.tier(e.tier) + " | " + summary + " | " + w.envAccess(e) + " |\n")
	}
	b.WriteString("\n" + w.p.T(msg.EnvmapRulesHeading) + "\n\n")
	for _, k := range []string{msg.EnvmapRulesTools, msg.EnvmapRulesRefused, msg.EnvmapRulesSecrets, msg.EnvmapRulesProduction} {
		b.WriteString("- " + w.p.T(k) + "\n")
	}
	b.WriteString("\n" + w.p.T(msg.EnvmapReferences) + "\n")
	return b.Bytes()
}

// envAccess is the "what you can do" of an environment's row: when the environment allows
// something, what each of its servers and databases with that same access allows; otherwise the
// environment's state.
func (w writer) envAccess(e *envGroup) string {
	if e.access.State != StateAllowed && e.access.State != StateNeedsSecret {
		return w.access("", e.access)
	}
	var phrases []string
	for _, r := range slices.Concat(e.databases, e.servers) {
		if r.Access.State == e.access.State {
			if s := w.access(r.Entry.Kind, r.Access); !slices.Contains(phrases, s) {
				phrases = append(phrases, s)
			}
		}
	}
	if len(phrases) == 0 {
		// The environment's access came from elsewhere, without a server or database to say
		// what it is for.
		return w.access(resource.KindDatabase, e.access)
	}
	return strings.Join(phrases, w.p.T(msg.EnvmapListSeparator))
}

// access is what the person can do, as a phrase. k is the kind of the entry, which decides the
// wording of an access that allows something.
func (w writer) access(k string, a Access) string {
	secrets := w.names(a.MissingSecrets)
	need := a.State == StateNeedsSecret
	switch a.State {
	case StateAllowed, StateNeedsSecret:
	case StateNoChannel:
		return w.p.T(msg.EnvmapAccessNoChannel)
	case StateNotGranted:
		return w.p.T(msg.EnvmapAccessNotGranted)
	default:
		return w.p.T(msg.EnvmapAccessForbidden)
	}
	key := msg.EnvmapAccessDatabaseRead
	switch {
	case k == resource.KindServer && a.Level == kind.LevelExec && need:
		key = msg.EnvmapAccessServerExecNeedsSecret
	case k == resource.KindServer && a.Level == kind.LevelExec:
		key = msg.EnvmapAccessServerExec
	case k == resource.KindServer && need:
		key = msg.EnvmapAccessServerReadNeedsSecret
	case k == resource.KindServer:
		key = msg.EnvmapAccessServerRead
	case a.Level == kind.LevelWrite && need:
		key = msg.EnvmapAccessDatabaseWriteNeedsSecret
	case a.Level == kind.LevelWrite:
		key = msg.EnvmapAccessDatabaseWrite
	case need:
		key = msg.EnvmapAccessDatabaseReadNeedsSecret
	}
	return w.p.T(key, i18n.V("secrets", secrets))
}

// connects reports whether the map may say how the AI reaches an entry: not where it must not
// connect.
func connects(a Access) bool {
	return a.State != StateForbidden && a.State != StateNotGranted
}

func (w writer) page(e *envGroup, envs []*envGroup) []byte {
	var b bytes.Buffer
	title := e.code
	if e.self != nil {
		if name := w.text(e.self.Entry.Name); name != "" && name != e.code {
			title += " " + name
		}
	}
	b.WriteString("# " + title + "\n\n")
	if e.self != nil {
		if s := w.text(e.self.Entry.Summary); s != "" {
			b.WriteString(s + "\n\n")
		}
	}
	b.WriteString("- " + w.field(msg.EnvmapFieldTier, w.tier(e.tier)) + "\n")
	b.WriteString("- " + w.field(msg.EnvmapFieldAccess, w.envAccess(e)) + "\n\n")
	switch e.access.State {
	case StateForbidden:
		b.WriteString("> " + w.p.T(msg.EnvmapPageForbidden) + "\n\n")
	case StateNotGranted:
		b.WriteString("> " + w.p.T(msg.EnvmapPageNotGranted) + "\n\n")
	}
	if e.self == nil {
		b.WriteString(w.p.T(msg.EnvmapPageNotInMap) + "\n\n")
	}

	var self *kind.EnvEntry
	if e.self != nil {
		self = e.self.Entry.Env
	}
	if self != nil && len(self.URLs) > 0 {
		b.WriteString("## " + w.p.T(msg.EnvmapSectionUrls) + "\n\n")
		for _, u := range self.URLs {
			b.WriteString("- " + w.link(u.Name, u.URL) + "\n")
		}
		b.WriteString("\n")
	}
	if self != nil && len(self.Accounts) > 0 && connects(e.access) {
		b.WriteString("## " + w.p.T(msg.EnvmapSectionAccounts) + "\n\n")
		for _, a := range self.Accounts {
			b.WriteString("- " + w.label(w.text(a.Name), code(w.text(a.User))) + "\n")
		}
		b.WriteString("\n" + w.p.T(msg.EnvmapAccountsNote) + "\n\n")
	}
	if len(e.servers) > 0 {
		b.WriteString("## " + w.p.T(msg.EnvmapSectionServers) + "\n\n")
		for _, r := range e.servers {
			w.server(&b, r)
		}
	}
	if len(e.databases) > 0 {
		b.WriteString("## " + w.p.T(msg.EnvmapSectionDatabases) + "\n\n")
		for _, r := range e.databases {
			w.database(&b, r)
		}
	}
	if self != nil && len(self.Rules) > 0 {
		b.WriteString("## " + w.p.T(msg.EnvmapSectionRules) + "\n\n")
		for _, r := range self.Rules {
			b.WriteString("- " + w.text(r) + "\n")
		}
		b.WriteString("\n")
	}
	if self != nil && len(self.Depends) > 0 {
		b.WriteString("## " + w.p.T(msg.EnvmapSectionDepends) + "\n\n")
		for _, d := range self.Depends {
			var item string
			if d.Env != "" {
				item = code(d.Env)
				if slices.ContainsFunc(envs, func(g *envGroup) bool { return g.code == d.Env }) {
					item = "[" + d.Env + "](" + d.Env + ".md)"
				}
			} else {
				item = w.link(d.Name, d.URL)
			}
			if note := w.text(d.Note); note != "" {
				item += " — " + note
			}
			b.WriteString("- " + item + "\n")
		}
		b.WriteString("\n")
	}
	return append(bytes.TrimRight(b.Bytes(), "\n"), '\n')
}

func (w writer) heading(b *bytes.Buffer, r Resolved) {
	title := r.Entry.Code
	if name := w.text(r.Entry.Name); name != "" && name != r.Entry.Code {
		title += " " + name
	}
	b.WriteString("### " + title + "\n\n")
	if s := w.text(r.Entry.Summary); s != "" {
		b.WriteString(s + "\n\n")
	}
}

func (w writer) server(b *bytes.Buffer, r Resolved) {
	s := r.Entry.Server
	w.heading(b, r)
	open := connects(r.Access)
	line := func(key, value string) {
		if value != "" {
			b.WriteString("- " + w.field(key, value) + "\n")
		}
	}
	line(msg.EnvmapFieldHost, code(w.text(s.Host)))
	line(msg.EnvmapFieldOs, w.text(s.OS))
	line(msg.EnvmapFieldRole, w.text(s.Role))
	if open {
		line(msg.EnvmapFieldVia, code(s.Via))
		line(msg.EnvmapFieldLogin, w.login(s.Login.Method))
		line(msg.EnvmapFieldLoginUser, code(w.text(s.Login.User)))
	}
	line(msg.EnvmapFieldAccess, w.access(resource.KindServer, r.Access))
	if len(s.Paths) > 0 {
		b.WriteString("- " + w.field(msg.EnvmapFieldPaths, "") + "\n")
		for _, p := range s.Paths {
			item := code(w.text(p.Path))
			if note := w.text(p.Note); note != "" {
				item += " — " + note
			}
			b.WriteString("  - " + item + "\n")
		}
	}
	b.WriteString("\n")
}

func (w writer) database(b *bytes.Buffer, r Resolved) {
	d := r.Entry.Database
	w.heading(b, r)
	open := connects(r.Access)
	line := func(key, value string) {
		if value != "" {
			b.WriteString("- " + w.field(key, value) + "\n")
		}
	}
	engine := engineName(d.Engine)
	if v := w.text(d.Version); v != "" {
		engine += " " + v
	}
	line(msg.EnvmapFieldEngine, engine)
	line(msg.EnvmapFieldHost, code(w.text(d.Host)))
	if open && d.Port > 0 {
		line(msg.EnvmapFieldPort, strconv.Itoa(d.Port))
	}
	line(msg.EnvmapFieldDatabase, code(w.text(d.Database)))
	if open {
		line(msg.EnvmapFieldVia, code(d.Via))
		if d.Read != nil {
			line(msg.EnvmapFieldReadAccount, w.account(*d.Read))
		}
		if d.Write != nil {
			line(msg.EnvmapFieldWriteAccount, w.account(*d.Write))
		}
		var channels []string
		for _, c := range sortedSet(r.Entry.Channels) {
			channels = append(channels, code(c))
		}
		line(msg.EnvmapFieldChannels, strings.Join(channels, w.p.T(msg.EnvmapNameSeparator)))
		if d.Access.MaxRows > 0 {
			line(msg.EnvmapFieldMaxRows, strconv.Itoa(d.Access.MaxRows))
		}
		if d.Access.Timeout > 0 {
			line(msg.EnvmapFieldTimeout, d.Access.Timeout.String())
		}
	}
	line(msg.EnvmapFieldAccess, w.access(resource.KindDatabase, r.Access))
	if len(d.Notes) > 0 {
		b.WriteString("- " + w.field(msg.EnvmapFieldNotes, "") + "\n")
		for _, n := range d.Notes {
			b.WriteString("  - " + w.text(n) + "\n")
		}
	}
	b.WriteString("\n")
}

func (w writer) account(a kind.DatabaseAccount) string {
	if a.NoAI {
		return w.p.T(msg.EnvmapAccountNoAi, i18n.V("user", code(w.text(a.User))))
	}
	return code(w.text(a.User))
}

func (w writer) login(method string) string {
	switch method {
	case kind.LoginSSHKey:
		return w.p.T(msg.EnvmapLoginSshKey)
	case kind.LoginSSHCert:
		return w.p.T(msg.EnvmapLoginSshCert)
	case kind.LoginPassword:
		return w.p.T(msg.EnvmapLoginPassword)
	case kind.LoginNone:
		return w.p.T(msg.EnvmapLoginNone)
	}
	return w.text(method)
}

func (w writer) tier(t resource.Tier) string {
	switch t {
	case resource.TierDev:
		return w.p.T(msg.EnvmapTierDev)
	case resource.TierTest:
		return w.p.T(msg.EnvmapTierTest)
	case resource.TierStaging:
		return w.p.T(msg.EnvmapTierStaging)
	case resource.TierProd:
		return w.p.T(msg.EnvmapTierProd)
	}
	return w.p.T(msg.EnvmapTierUnknown)
}

// field is a label and its value, as "**Host**: value". An empty value leaves the label, for a
// list that follows.
func (w writer) field(key, value string) string {
	return w.label(w.p.T(key), value)
}

func (w writer) label(label, value string) string {
	if value == "" {
		return w.p.T(msg.EnvmapLabelOnly, i18n.V("label", label))
	}
	return w.p.T(msg.EnvmapLabel, i18n.V("label", label), i18n.V("value", value))
}

// link is a named address. A user name or password in the address is left out.
func (w writer) link(name, address string) string {
	address = withoutUserInfo(w.text(address))
	if name = w.text(name); name == "" {
		return address
	}
	return w.label(name, address)
}

// names writes secret names as code, in the language's list form.
func (w writer) names(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = code(n)
	}
	return strings.Join(out, w.p.T(msg.EnvmapNameSeparator))
}

// secretRef is a reference to a secret as the repository writes one.
var secretRef = regexp.MustCompile(`\$\{secret:([^}]*)\}`)

// text is free text from the repository, on one line, with every secret reference turned into
// the secret's name: the map never carries a reference the AI could try to resolve, and an
// address or a rule may have had one by mistake.
func (w writer) text(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = secretRef.ReplaceAllStringFunc(s, func(m string) string {
		return w.p.T(msg.EnvmapSecretRef, i18n.V("name", secretRef.FindStringSubmatch(m)[1]))
	})
	// What is left of a reference that does not close.
	return strings.ReplaceAll(s, "${secret:", "secret:")
}

// withoutUserInfo drops the user name and password of an address that has them.
func withoutUserInfo(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.User == nil {
		return address
	}
	u.User = nil
	return u.String()
}

// cell makes text safe for a cell of a Markdown table.
func cell(s string) string {
	return strings.ReplaceAll(s, "|", `\|`)
}

// code writes s as inline code; empty stays empty.
func code(s string) string {
	if s == "" {
		return ""
	}
	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		return fence + " " + s + " " + fence
	}
	return fence + s + fence
}

func engineName(e string) string {
	switch e {
	case kind.EnginePostgres:
		return "PostgreSQL"
	case kind.EngineMySQL:
		return "MySQL"
	case kind.EngineSQLite:
		return "SQLite"
	case kind.EngineRedis:
		return "Redis"
	case kind.EngineMongoDB:
		return "MongoDB"
	}
	return e
}

// quote writes s as a YAML scalar in double quotes. A JSON string is one.
func quote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	return strings.TrimSuffix(b.String(), "\n")
}
