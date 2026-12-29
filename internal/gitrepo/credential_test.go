// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package gitrepo_test

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/code2rich/rigdepot/internal/gitrepo"
)

// TestCredentialIsSentAsBasicAuth: a credential reaches an https server as basic authentication,
// with the address's user name or the default one, and never shows in the error.
func TestCredentialIsSentAsBasicAuth(t *testing.T) {
	const token = "<placeholder-token>-0123456789"
	var mu sync.Mutex
	var got []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		sent, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(auth, "Basic "))
		if _, password, _ := strings.Cut(string(sent), ":"); password == "" {
			// git signs in when it is asked to (before, it sends at most the address's user name)
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			http.Error(w, "sign in", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		got = append(got, auth)
		mu.Unlock()
		http.Error(w, "repository not found", http.StatusNotFound)
	}))
	defer srv.Close()
	t.Setenv("GIT_SSL_NO_VERIFY", "1") // the test server's certificate is self-signed

	f := newFetcher(t, gitrepo.Options{Timeout: 30 * time.Second})
	basic := func(user string) string {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+token))
	}
	for _, c := range []struct {
		url, user, want string
	}{
		{srv.URL + "/example/resources.git", "", basic("oauth2")},
		{strings.Replace(srv.URL, "https://", "https://deploy-user@", 1) + "/example/resources.git", "", basic("deploy-user")},
		{srv.URL + "/example/resources.git", "someone", basic("someone")},
	} {
		mu.Lock()
		got = nil
		mu.Unlock()
		_, err := f.Snapshot(context.Background(), gitrepo.Source{URL: c.url, Credential: &gitrepo.Credential{Username: c.user, Password: token}})
		if !errors.Is(err, gitrepo.ErrFetch) {
			t.Fatalf("%s: err = %v, want ErrFetch", c.url, err)
		}
		if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), base64.StdEncoding.EncodeToString([]byte(token))[:8]) {
			t.Errorf("the error shows the credential: %v", err)
		}
		mu.Lock()
		if len(got) == 0 || got[0] != c.want {
			t.Errorf("%s: Authorization = %q, want %q", c.url, got, c.want)
		}
		mu.Unlock()
	}
}

// TestCredentialStaysWithItsHost: when the server redirects to another host, that host does not
// get the credential, neither when it asks for one nor when it does not; a redirect on the same
// host keeps it.
func TestCredentialStaysWithItsHost(t *testing.T) {
	const token = "<placeholder-token>-0123456789"
	const advertisement = "001e# service=git-upload-pack\n0000000eversion 2\n000cls-refs\n000afetch\n0000"
	t.Setenv("GIT_SSL_NO_VERIFY", "1") // the test servers' certificates are self-signed
	var mu sync.Mutex
	var posts int
	var auths []string
	target := func(asks bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			auth := r.Header.Get("Authorization")
			mu.Lock()
			if auth != "" {
				auths = append(auths, auth)
			}
			if r.Method == http.MethodPost {
				posts++
			}
			mu.Unlock()
			switch {
			case asks && auth == "":
				w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
				http.Error(w, "sign in", http.StatusUnauthorized)
			case r.Method == http.MethodGet:
				w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
				io.WriteString(w, advertisement)
			default:
				http.Error(w, "that is all", http.StatusInternalServerError)
			}
		}
	}
	fetch := func(url string) error {
		t.Helper()
		mu.Lock()
		posts, auths = 0, nil
		mu.Unlock()
		f := newFetcher(t, gitrepo.Options{Timeout: 30 * time.Second})
		_, err := f.Snapshot(context.Background(), gitrepo.Source{URL: url, Credential: &gitrepo.Credential{Password: token}})
		if !errors.Is(err, gitrepo.ErrFetch) {
			t.Fatalf("err = %v, want ErrFetch", err)
		}
		return err
	}
	for _, asks := range []bool{false, true} { // whether the other host asks for a sign-in
		for _, first := range []bool{false, true} { // whether the first one does, before it redirects
			other := httptest.NewTLSServer(target(asks))
			to := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if first && r.Header.Get("Authorization") == "" {
					w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
					http.Error(w, "sign in", http.StatusUnauthorized)
					return
				}
				http.Redirect(w, r, to+r.URL.String(), http.StatusFound)
			}))
			err := fetch(srv.URL + "/example/resources.git")
			mu.Lock()
			if len(auths) > 0 {
				t.Errorf("asks=%v first=%v: the other host got %q", asks, first, auths)
			}
			if host := strings.TrimPrefix(to, "https://"); !strings.Contains(err.Error(), "another host") || !strings.Contains(err.Error(), host) {
				t.Errorf("asks=%v first=%v: the error does not name the other host: %v", asks, first, err)
			}
			if strings.Contains(err.Error(), token) {
				t.Errorf("the error shows the credential: %v", err)
			}
			mu.Unlock()
			srv.Close()
			other.Close()
		}
	}

	same := target(true)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rest, ok := strings.CutPrefix(r.URL.String(), "/old/"); ok {
			if r.Header.Get("Authorization") == "" { // as for a private repository that was renamed
				w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
				http.Error(w, "sign in", http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, "/new/"+rest, http.StatusMovedPermanently)
			return
		}
		same(w, r)
	}))
	defer srv.Close()
	err := fetch(srv.URL + "/old/resources.git")
	mu.Lock()
	defer mu.Unlock()
	if len(auths) < 2 || posts == 0 {
		t.Errorf("after a redirect on the same host: %d requests with the credential, %d posts: %v", len(auths), posts, err)
	}
}

func TestCredentialOnlyForHTTPS(t *testing.T) {
	r := newRepo(t)
	r.write("a.md", "a\n", 0o644)
	r.commit("first")
	f := newFetcher(t, gitrepo.Options{AllowLocal: true})
	cred := &gitrepo.Credential{Password: "<placeholder-token>"}
	for _, addr := range []string{r.bare(), "git@git.example.com:team/resources.git"} {
		if _, err := f.Snapshot(context.Background(), gitrepo.Source{URL: addr, Credential: cred}); !errors.Is(err, gitrepo.ErrAddress) {
			t.Errorf("%s: err = %v, want ErrAddress", addr, err)
		}
	}
	if _, err := f.Snapshot(context.Background(), gitrepo.Source{URL: "https://git.example.com/r.git", Credential: &gitrepo.Credential{Password: "a\nb"}}); !errors.Is(err, gitrepo.ErrAddress) {
		t.Errorf("a token with a line break: err = %v, want ErrAddress", err)
	}
}

func TestCheckAddress(t *testing.T) {
	for _, c := range []struct {
		addr, want string
		local      bool
	}{
		{"https://git.example.com/r.git", "https", false},
		{"ssh://git@git.example.com/r.git", "ssh", false},
		{"git@git.example.com:team/r.git", "ssh", false},
		{"file:///srv/r.git", "file", true},
	} {
		got, err := gitrepo.CheckAddress(c.addr, c.local)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", c.addr, got, err, c.want)
		}
	}
	for _, addr := range []string{"http://git.example.com/r.git", "file:///srv/r.git", "ext::sh -c x", "/srv/r.git"} {
		if _, err := gitrepo.CheckAddress(addr, false); !errors.Is(err, gitrepo.ErrAddress) {
			t.Errorf("%s: err = %v, want ErrAddress", addr, err)
		}
	}
}
