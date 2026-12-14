/*
Purpose: Recognize Azure CLI authentication and locate tools omitted from Finder's PATH.
Used by: Configuration snapshots and credential review.
Responsibilities: Preserve explicit commands and environment overrides.
Important: Discovery never runs a helper or changes the application environment.
*/
package config

import (
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	api "k8s.io/client-go/tools/clientcmd/api"
)

func UsesAzureCLI(h *api.ExecConfig) bool {
	if h == nil || filepath.Base(h.Command) != "kubelogin" || len(h.Args) < 2 || h.Args[0] != "get-token" {
		return false
	}
	found := false
	for i := 1; i < len(h.Args); i++ {
		arg := h.Args[i]
		switch {
		case arg == "--":
			return found
		case arg == "--login" || arg == "-l":
			i++
			if found || i >= len(h.Args) || h.Args[i] != "azurecli" {
				return false
			}
			found = true
		case strings.HasPrefix(arg, "--login=") || strings.HasPrefix(arg, "-l="):
			if found || (arg != "--login=azurecli" && arg != "-l=azurecli") {
				return false
			}
			found = true
		}
	}
	return found
}

func findLocalTool(name string) (string, error) {
	path, err := exec.LookPath(name)
	if runtime.GOOS != "darwin" || !errors.Is(err, exec.ErrNotFound) || (name != "kubelogin" && name != "az") {
		return path, err
	}
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if home, e := os.UserHomeDir(); e == nil && filepath.IsAbs(home) && !strings.Contains(home, ":") {
		dirs = append([]string{filepath.Join(home, ".local", "bin")}, dirs...)
	}
	for _, dir := range dirs {
		if candidate, e := exec.LookPath(filepath.Join(dir, name)); e == nil {
			return candidate, nil
		}
	}
	return "", err
}

func configureAzureCLI(h *api.ExecConfig) {
	if runtime.GOOS != "darwin" || !UsesAzureCLI(h) {
		return
	}
	for _, entry := range h.Env {
		if entry.Name == "PATH" {
			return
		}
	}
	if _, err := exec.LookPath("az"); !errors.Is(err, exec.ErrNotFound) {
		return
	}
	if az, err := findLocalTool("az"); err == nil {
		path := filepath.Dir(az)
		if current := os.Getenv("PATH"); current != "" {
			path = current + ":" + path
		}
		h.Env = append(h.Env, api.ExecEnvVar{Name: "PATH", Value: path})
	}
}

// AKSAudience is the Microsoft Entra resource for managed AKS in Azure public cloud.
const AKSAudience = "6dae42f8-4368-4678-94ff-3960e28e3630"

// StandardAKS recognizes only the default local Azure CLI profile. No command,
// argument, environment or target override from kubeconfig reaches Azure CLI.
func (r Resolved) StandardAKS() bool {
	if runtime.GOOS != "darwin" || r.source != "default" || !r.HasHelper() {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) || r.sources != filepath.Join(home, ".kube", "config") {
		return false
	}
	c := r.cfg
	h := c.ExecProvider
	if h.Command != "kubelogin" || len(h.Env) != 0 || h.ProvideClusterInfo || h.Config != nil ||
		(h.APIVersion != "client.authentication.k8s.io/v1beta1" && h.APIVersion != "client.authentication.k8s.io/v1") ||
		(h.InteractiveMode != api.IfAvailableExecInteractiveMode && h.InteractiveMode != api.NeverExecInteractiveMode) ||
		!slices.Equal(h.Args, []string{"get-token", "--login", "azurecli", "--server-id", AKSAudience}) {
		return false
	}
	if c.Insecure || c.ServerName != "" || len(c.CAData) == 0 || c.Proxy != nil || c.Impersonate.UserName != "" ||
		c.Username != "" || c.Password != "" || c.BearerToken != "" || c.BearerTokenFile != "" || len(c.CertData)+len(c.KeyData) > 0 {
		return false
	}
	u, err := url.Parse(c.Host)
	return err == nil && u.Scheme == "https" && u.User == nil && strings.HasSuffix(u.Hostname(), ".azmk8s.io") &&
		(u.Port() == "" || u.Port() == "443") && u.Path == "" && u.RawQuery == "" && u.Fragment == ""
}
