// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package gitrepo

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Credential is a read-only token for an https repository, sent as HTTP basic authentication.
//
// It is handed to git through its environment (GIT_CONFIG_COUNT and friends, git 2.31 or
// later), as an extra header, and goes to the repository's host only, not to another one a redirect leads to; never on the command line, where other users of the computer
// could read it, and never stored in the cache repository.
type Credential struct {
	// Username goes with the token. Most hosts ignore it for tokens; empty means the address's
	// own user name ("https://oauth2@git.example.com/…") or else "oauth2".
	Username string
	// Password is the token.
	Password string
}

// defaultUsername is the user name sent with a token when the address names none. GitLab
// documents it for tokens; GitHub and most others ignore the name.
const defaultUsername = "oauth2"

// CheckAddress reports whether raw is an address a Fetcher with allowLocal would accept, and
// returns its transport: "https", "ssh" or "file". The error wraps ErrAddress.
func CheckAddress(raw string, allowLocal bool) (string, error) {
	addr, err := parseAddress(raw, allowLocal)
	if err != nil {
		return "", err
	}
	return string(addr.transport), nil
}

// authConfig returns what makes git send c to the host of addr; nil without one.
func authConfig(addr address, c *Credential) (*auth, error) {
	if c == nil {
		return nil, nil
	}
	if addr.transport != transportHTTPS {
		return nil, fmt.Errorf("%w: %q: a token can only be sent to an https address", ErrAddress, addr.shown)
	}
	if c.Password == "" || strings.ContainsAny(c.Password+c.Username, "\r\n\x00") || strings.Contains(c.Username, ":") {
		return nil, fmt.Errorf("%w: %q: the credential is empty or holds characters a header cannot carry", ErrAddress, addr.shown)
	}
	u, err := url.Parse(addr.arg)
	if err != nil {
		return nil, fmt.Errorf("%w: %q: not a valid URL", ErrAddress, addr.shown)
	}
	user := c.Username
	if user == "" && u.User != nil {
		user = u.User.Username()
	}
	if user == "" {
		user = defaultUsername
	}
	basic := base64.StdEncoding.EncodeToString([]byte(user + ":" + c.Password))
	// Scoped to the scheme and host, so that nothing else git talks to gets it. That alone does
	// not cover redirects: git picks the header by the address it starts with, and repeats it on
	// whatever host a redirect leads to. So it follows none; fetch does, on the same host.
	scope := "http.https://" + u.Host + "/"
	return &auth{
		config: [][2]string{
			{scope + ".extraHeader", "Authorization: Basic " + basic},
			{scope + ".followRedirects", "false"},
		},
		secrets: []string{"Authorization: Basic " + basic, basic, c.Password},
	}, nil
}

// auth is a credential as git gets it: configuration entries, passed in the environment, and
// what to mask in messages.
type auth struct {
	config  [][2]string
	secrets []string
}

// maxRedirects is how many redirects of a repository address are followed with a credential.
const maxRedirects = 5

// refsPath is what git adds to a repository's address for its first request.
const refsPath = "/info/refs"

var (
	redirectStatus = regexp.MustCompile(`returned error: 30[12378]\b`)
	locationHeader = regexp.MustCompile(`(?im)<= recv header: location: *(\S+)`)
)

// redirectedTo returns where addr redirects to, given the trace of git's requests
// (GIT_TRACE_CURL). A credential goes to the host it was given for and to no other, so another
// host, or plain http, is an error.
func redirectedTo(addr address, trace []byte) (address, error) {
	m := locationHeader.FindSubmatch(trace)
	if m == nil {
		return address{}, errors.New("the server redirects, and does not say where to")
	}
	from, err := url.Parse(addr.arg)
	if err != nil {
		return address{}, err
	}
	base := *from
	base.Path = strings.TrimSuffix(base.Path, "/") + refsPath
	to, err := base.Parse(string(m[1]))
	if err != nil {
		return address{}, errors.New("the server redirects to something that is not an address")
	}
	if to.Scheme != "https" || hostPort(to) != hostPort(from) {
		return address{}, fmt.Errorf("the address redirects to another host (%s://%s), which does not get the credential: "+
			"use the new address, with a credential for it", to.Scheme, to.Host)
	}
	path, ok := strings.CutSuffix(to.Path, refsPath)
	if !ok {
		return address{}, fmt.Errorf("the address redirects to %s, which is not a Git repository", to.Path)
	}
	next := url.URL{Scheme: to.Scheme, User: from.User, Host: from.Host, Path: path}
	return parseAddress(next.String(), false)
}

// hostPort is the host and port of an https address, for comparing.
func hostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "443"
	}
	return strings.ToLower(u.Hostname()) + ":" + port
}

// withConfig adds configuration entries to an environment through GIT_CONFIG_COUNT, after the
// ones the environment already carries.
func withConfig(env []string, entries [][2]string) []string {
	if len(entries) == 0 {
		return env
	}
	n := 0
	out := env[:0:0]
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		if strings.EqualFold(name, "GIT_CONFIG_COUNT") {
			if v, err := strconv.Atoi(value); err == nil && v > 0 {
				n = v
			}
			continue
		}
		out = append(out, kv)
	}
	for i, e := range entries {
		idx := strconv.Itoa(n + i)
		out = append(out, "GIT_CONFIG_KEY_"+idx+"="+e[0], "GIT_CONFIG_VALUE_"+idx+"="+e[1])
	}
	return append(out, "GIT_CONFIG_COUNT="+strconv.Itoa(n+len(entries)))
}
