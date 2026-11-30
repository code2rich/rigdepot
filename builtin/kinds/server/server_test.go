// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package server

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/kind/kindtest"
	"github.com/code2rich/rigdepot/ext/resource"
)

func TestMain(m *testing.M) { kindtest.Main(m) }

func TestKind(t *testing.T) { kindtest.Run(t, New(), "testdata") }

func parse(t *testing.T, code string) spec {
	t.Helper()
	s, err := New().Parse(resource.Ref{Kind: resource.KindServer, Code: code}, os.DirFS("testdata/valid"))
	if err != nil {
		t.Fatal(err)
	}
	return s.(spec)
}

// The entry is the description as written, without the key: not the secret, not its name.
func TestMapEntry(t *testing.T) {
	got := parse(t, "shop-test-app").MapEntry()
	want := kind.MapEntry{
		Kind:    resource.KindServer,
		Code:    "shop-test-app",
		Name:    "商城测试应用服务器",
		Summary: "跑 shop-api 和定时任务 shop-job",
		Server: &kind.ServerEntry{
			Env:   "shop-test",
			Host:  "app01.shop-test.example.com",
			OS:    "linux",
			Role:  "应用服务器（shop-api、shop-job）",
			Via:   "shop-test-bastion",
			Login: kind.ServerLogin{Method: kind.LoginSSHKey, User: "deploy"},
			Paths: []kind.MapPath{
				{Path: "/var/log/shop/", Note: "应用日志，按天切分，app.log 是当天的"},
				{Path: "/opt/shop/current/", Note: "当前部署的版本，只读"},
			},
			Access: kind.ServerAccess{Level: kind.LevelRead, Allow: []string{"tail", "cat", "less", "grep", "ls", "ps", "df", "journalctl"}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("entry:\n got %#v\nwant %#v", *got.Server, *want.Server)
	}

	// Changing the entry handed out changes nothing in the resource.
	got.Server.Paths[0].Path = "/changed"
	got.Server.Access.Allow[0] = "changed"
	if again := parse(t, "shop-test-app"); !reflect.DeepEqual(again.MapEntry(), want) {
		t.Error("the entry shares its slices with the resource")
	}
	s := parse(t, "shop-test-app")
	e := s.MapEntry()
	e.Server.Paths[0].Path = "/changed"
	if s.MapEntry().Server.Paths[0].Path == "/changed" {
		t.Error("the entry shares its paths with the resource")
	}
}

// A server that does not say leaves the level to its environment's tier: the entry's level is
// empty, not a level the kind made up.
func TestLevelLeftToTheTier(t *testing.T) {
	a := parse(t, "minimal").MapEntry().Server.Access
	if a.Level != "" || a.Allow != nil {
		t.Errorf("minimal: access %+v, want an empty level and no list", a)
	}
	if got := parse(t, "shop-test-bastion").MapEntry().Server.Access.Level; got != kind.LevelNone {
		t.Errorf("shop-test-bastion: level %q, want none", got)
	}
}

func TestRefs(t *testing.T) {
	for code, want := range map[string][]string{
		"shop-test-app":     {"shop-test", "shop-test-bastion"},
		"shop-test-bastion": {"shop-test"},
		"minimal":           {"my-vm"},
	} {
		if got := parse(t, code).Refs(); !slices.Equal(got, want) {
			t.Errorf("%s: refs %v, want %v", code, got, want)
		}
	}
}

func TestSecrets(t *testing.T) {
	for code, want := range map[string][]string{
		"shop-test-app":     {"SHOP_TEST_SSH_KEY"},
		"pay-test-win":      {"PAY_TEST_WIN_PASSWORD"},
		"shop-test-bastion": nil,
	} {
		if got := parse(t, code).Secrets(); !slices.Equal(got, want) {
			t.Errorf("%s: secrets %v, want %v", code, got, want)
		}
	}
}

// The built-in list is the design's read-only commands and more of their kind; nothing on it
// changes the server, and handing it out does not let a caller change it.
func TestReadCommands(t *testing.T) {
	got := ReadCommands()
	if !slices.IsSorted(got) || len(slices.Compact(slices.Clone(got))) != len(got) {
		t.Errorf("ReadCommands() = %v, want sorted, each once", got)
	}
	for _, c := range []string{"tail", "cat", "less", "grep", "ls", "ps", "df", "journalctl"} {
		if !slices.Contains(got, c) {
			t.Errorf("ReadCommands() lacks %q", c)
		}
	}
	for _, c := range []string{"rm", "mv", "cp", "sh", "bash", "kill", "sudo", "tee", "vi", "vim", "find", "xargs", "systemctl"} {
		if slices.Contains(got, c) {
			t.Errorf("ReadCommands() has %q, which can change the server", c)
		}
	}
	got[0] = "rm"
	if ReadCommands()[0] == "rm" {
		t.Error("ReadCommands hands out its own list")
	}
}

// The reasons a server is refused name what to fix.
func TestRefusals(t *testing.T) {
	cases := []struct {
		name, yaml, want string
	}{
		{"own jump host", "env: shop\nhost: h\nvia: srv\n", "via: the server is its own jump host"},
		{"jump host is the environment", "env: shop\nhost: h\nvia: shop\n", `via: "shop" is the server's environment`},
		{"widened list", "env: shop\nhost: h\naccess: {allow: [tail, rm]}\n", `access.allow.1: "rm" is not one of the read level's commands`},
		{"repeated command", "env: shop\nhost: h\naccess: {allow: [tail, tail]}\n", `access.allow.1: "tail" is listed twice`},
		{"spliced reference", "env: shop\nhost: h\nlogin: {method: password, password: \"x${secret:ABC}\"}\n", "login.password: a secret is written ${secret:NAME} as the whole value"},
		{"two references", "env: shop\nhost: h\nlogin: {method: password, password: \"${secret:ABC}${secret:DEF}\"}\n", "login.password: a secret is written"},
		{"bad secret name", "env: shop\nhost: h\nlogin: {method: ssh-key, key: \"${secret:abc}\"}\n", `login.key: "abc" is not a secret name`},
		{"reference in a note", "env: shop\nhost: h\npaths: [{path: /l, note: \"${secret:ABC}\"}]\n", "paths.0.note: a ${secret:…} may only be"},
		{"reference as a key", "env: shop\nhost: h\nx-${secret:ABC}: 1\n", "x-${secret:ABC}: a ${secret:…} may only be"},
		{"unknown method", "env: shop\nhost: h\nlogin: {method: telnet}\n", `login.method: "telnet" is none of`},
		{"no environment", "host: h\n", `env: "" is not the code of an environment`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := fstest.MapFS{"srv.yaml": {Data: []byte("meta: {name: S}\n" + c.yaml)}}
			_, err := New().Parse(resource.Ref{Kind: resource.KindServer, Code: "srv"}, files)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Parse: %v; want a refusal with %q", err, c.want)
			}
		})
	}
}
