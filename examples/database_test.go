// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package examples

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/code2rich/rigdepot/builtin/kinds/database"
	"github.com/code2rich/rigdepot/ext/kind"
	"github.com/code2rich/rigdepot/ext/resource"
	"github.com/code2rich/rigdepot/internal/repoformat"
)

// stubEnv stands in for the environment kind: envs/<code>.yaml, read as long as it is YAML.
type stubEnv struct{}

func (stubEnv) ID() string          { return resource.KindEnv }
func (stubEnv) Layout() kind.Layout { return kind.Layout{Dir: "envs", File: true, Ext: ".yaml"} }
func (stubEnv) Schema() []byte      { return []byte(`{"type": "object"}`) }
func (stubEnv) Forms() []kind.Form  { return nil }
func (stubEnv) Parse(resource.Ref, fs.FS) (kind.Spec, error) {
	return struct{}{}, nil
}

// A database whose environment or jump host the repository does not have fails, with the code
// it could not find; the databases next to it are read as usual.
func TestDatabaseOfAMissingEnvironmentFailsAlone(t *testing.T) {
	kinds := kind.NewRegistry()
	kinds.Register(database.New())
	kinds.Register(stubEnv{})
	repo, err := repoformat.Read(fstest.MapFS{
		"rigdepot.yaml":                   {Data: []byte("schema: 1\n")},
		"envs/shop-test.yaml":             {Data: []byte("meta: {name: 商城测试}\ntier: test\n")},
		"databases/shop-test-mysql.yaml":  {Data: []byte("meta: {name: 商城测试库}\nenv: shop-test\nengine: mysql\n")},
		"databases/pay-test-mysql.yaml":   {Data: []byte("meta: {name: 支付测试库}\nenv: pay-test\nengine: mysql\n")},
		"databases/shop-test-redis.yaml":  {Data: []byte("meta: {name: 商城测试缓存}\nenv: shop-test\nengine: redis\nvia: shop-test-bastion\n")},
		"databases/shop-test-orders.yaml": {Data: []byte("meta: {name: 商城订单库}\nenv: shop-test\nengine: postgres\naccess: {level: read}\n")},
	}, repoformat.Options{Kinds: kinds})
	if err != nil {
		t.Fatal(err)
	}
	var read []string
	for _, r := range repo.Resources {
		read = append(read, r.Ref.Code)
	}
	slices.Sort(read)
	if want := []string{"shop-test", "shop-test-mysql", "shop-test-orders"}; !slices.Equal(read, want) {
		t.Errorf("read %v, want %v", read, want)
	}
	failed := map[string]string{}
	for _, f := range repo.Failed {
		var msgs []string
		for _, is := range f.Issues {
			msgs = append(msgs, is.Message)
		}
		failed[f.Ref.Code] = strings.Join(msgs, "; ")
	}
	for code, missing := range map[string]string{"pay-test-mysql": `"pay-test"`, "shop-test-redis": `"shop-test-bastion"`} {
		if !strings.Contains(failed[code], missing) {
			t.Errorf("%s: failed with %q, want a reason that names %s", code, failed[code], missing)
		}
	}
	if len(failed) != 2 {
		t.Errorf("failed: %v", failed)
	}
}
