/*
Purpose: Verify Finder helper discovery with isolated executable fixtures.
Used by: macOS config tests.
Responsibilities: Exercise lookup precedence, child PATH and explicit overrides.
Important: No fixture or provider is executed.
*/
package config

import (
	"k8s.io/client-go/rest"
	api "k8s.io/client-go/tools/clientcmd/api"
	"os"
	"path/filepath"
	"testing"
)

func TestFinderAzure(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	local := filepath.Join(home, ".local", "bin")
	bin, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if err := os.MkdirAll(local, 0700); err != nil {
		t.Fatal(err)
	}
	install := func(dir, name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	install(local, "kubelogin")
	install(local, "az")
	install(local, "other")
	helper := &api.ExecConfig{Command: "kubelogin", Args: []string{"get-token", "--login", "azurecli"}}
	r := Resolved{cfg: &rest.Config{ExecProvider: helper}}
	frozen, err := r.FreezeHelper()
	if err != nil || frozen.HelperPath() != filepath.Join(local, "kubelogin") {
		t.Fatalf("Finder lookup: %v %q", err, frozen.HelperPath())
	}
	env := r.RESTConfig().ExecProvider.Env
	if len(env) != 1 || env[0].Name != "PATH" || env[0].Value != bin+":"+local || len(helper.Env) != 0 || os.Getenv("PATH") != bin {
		t.Fatalf("child PATH %v", env)
	}
	helper.Env = []api.ExecEnvVar{{Name: "PATH", Value: "/explicit"}}
	if got := r.RESTConfig().ExecProvider.Env; len(got) != 1 || got[0].Value != "/explicit" {
		t.Fatal("overrode configured PATH")
	}
	helper.Env = nil
	helper.Command = "other"
	if _, err := r.FreezeHelper(); err == nil || len(r.RESTConfig().ExecProvider.Env) > 0 {
		t.Fatal("extended unrelated helper")
	}
	helper.Command = filepath.Join(bin, "kubelogin")
	if _, err := r.FreezeHelper(); err == nil {
		t.Fatal("ignored explicit path")
	}
	helper.Command = "kubelogin"
	install(bin, "kubelogin")
	install(bin, "az")
	if f, err := r.FreezeHelper(); err != nil || f.HelperPath() != filepath.Join(bin, "kubelogin") || len(r.RESTConfig().ExecProvider.Env) > 0 {
		t.Fatal("ignored original PATH")
	}
}
