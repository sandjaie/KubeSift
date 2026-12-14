/*
Purpose: Verify the boundary for automatic AKS authentication.
Used by: macOS configuration tests.
Responsibilities: Reject unexpected endpoints, helper inputs and alternate sources.
Important: Tests never invoke Azure CLI.
*/
package config

import (
	"k8s.io/client-go/rest"
	api "k8s.io/client-go/tools/clientcmd/api"
	"path/filepath"
	"testing"
)

func TestStandardAKS(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := &rest.Config{Host: "https://fixture.westeurope.azmk8s.io:443", TLSClientConfig: rest.TLSClientConfig{CAData: []byte("fixture")}, ExecProvider: &api.ExecConfig{Command: "kubelogin", Args: []string{"get-token", "--login", "azurecli", "--server-id", AKSAudience}, APIVersion: "client.authentication.k8s.io/v1beta1", InteractiveMode: api.IfAvailableExecInteractiveMode}}
	r := Resolved{cfg: cfg, source: "default", sources: filepath.Join(home, ".kube", "config")}
	if !r.StandardAKS() {
		t.Fatal("standard AKS rejected")
	}
	for name, change := range map[string]func(*Resolved){
		"alternate":      func(v *Resolved) { v.source = "added" },
		"different path": func(v *Resolved) { v.sources += "-import" },
		"custom helper":  func(v *Resolved) { v.cfg.ExecProvider.Command = "/tmp/kubelogin" },
		"extra arg":      func(v *Resolved) { v.cfg.ExecProvider.Args = append(v.cfg.ExecProvider.Args, "--other") },
		"environment":    func(v *Resolved) { v.cfg.ExecProvider.Env = []api.ExecEnvVar{{Name: "HOME", Value: "/tmp"}} },
		"insecure":       func(v *Resolved) { v.cfg.Insecure = true },
		"http":           func(v *Resolved) { v.cfg.Host = "http://fixture.azmk8s.io" },
		"suffix":         func(v *Resolved) { v.cfg.Host = "https://fixture.azmk8s.io.invalid" },
		"port":           func(v *Resolved) { v.cfg.Host = "https://fixture.azmk8s.io:8443" },
		"tls override":   func(v *Resolved) { v.cfg.ServerName = "other" },
		"interactive":    func(v *Resolved) { v.cfg.ExecProvider.InteractiveMode = api.AlwaysExecInteractiveMode },
	} {
		t.Run(name, func(t *testing.T) {
			v := r
			v.cfg = rest.CopyConfig(cfg)
			v.cfg.ExecProvider = cfg.ExecProvider.DeepCopy()
			change(&v)
			if v.StandardAKS() {
				t.Fatal("unexpected automatic login")
			}
		})
	}
}
