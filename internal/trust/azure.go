/*
Purpose: Request an AKS token from the existing Azure CLI session.
Used by: The authentication guard for a standard AKS context only.
Responsibilities: Use a fixed CLI command with bounded execution and output.
Important: Never run the kubeconfig executable or forward its arguments or environment.
*/
package trust

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sandjaie/KubeSift/internal/config"
	"github.com/sandjaie/KubeSift/internal/model"
	"k8s.io/client-go/rest"
)

func (g *Guard) azureToken(ctx context.Context, cfg *rest.Config) (*rest.Config, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := []string{"account", "get-access-token", "--resource", config.AKSAudience, "--output", "json", "--only-show-errors"}
	path := "/opt/homebrew/bin/az"
	var data []byte
	var diagnostic boundedOutput
	var err error
	if g.runner != nil {
		data, err = g.runner(ctx, path, args, nil)
	} else {
		path, prefix := homebrewAzureCLI("/opt/homebrew", "/usr/local")
		if path == "" {
			return nil, model.Fail("helper_missing", "Azure CLI is missing. Install Azure CLI with Homebrew.")
		}
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Dir = "/"
		cmd.Env = azureEnvironment(prefix)
		// Expose only Write so io.Copy cannot bypass the output limit via ReadFrom.
		cmd.Stderr = struct{ io.Writer }{&diagnostic}
		cmd.WaitDelay = time.Second
		output := &boundedOutput{}
		cmd.Stdout = struct{ io.Writer }{output}
		err = cmd.Run()
		data = output.Bytes()
	}
	if ctx.Err() != nil {
		return nil, model.Fail("cancelled", "Azure credential request cancelled or timed out")
	}
	if err != nil {
		return nil, azureFailure(diagnostic.Bytes())
	}
	var response struct {
		Token   string `json:"accessToken"`
		Expires int64  `json:"expires_on"`
	}
	if len(data) > 1<<20 || json.Unmarshal(data, &response) != nil || response.Token == "" || response.Expires <= g.now().Unix() {
		return nil, model.Fail("invalid", "Azure CLI returned an invalid or expired AKS token")
	}
	endpoint, err := url.Parse(cfg.Host)
	if err != nil {
		return nil, model.Fail("invalid", "Invalid AKS endpoint")
	}
	cfg.Wrap(func(next http.RoundTripper) http.RoundTripper { return aksTransport{host: endpoint.Host, next: next} })
	cfg.ExecProvider = nil
	cfg.BearerToken = response.Token
	return cfg, nil
}

// A redirect must never cause a fresh bearer token to be attached to another origin.
type aksTransport struct {
	host string
	next http.RoundTripper
}

func (t aksTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != t.host || (req.Host != "" && req.Host != t.host) {
		return nil, model.Fail("invalid", "AKS request left the selected endpoint")
	}
	return t.next.RoundTrip(req)
}
func (t aksTransport) WrappedRoundTripper() http.RoundTripper { return t.next }

// Follow the formula link once and execute only its canonical Cellar entry.
func homebrewAzureCLI(prefixes ...string) (string, string) {
	for _, prefix := range prefixes {
		path, err := filepath.EvalSymlinks(filepath.Join(prefix, "bin", "az"))
		if err != nil {
			continue
		}
		root := filepath.Join(prefix, "Cellar", "azure-cli")
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) != 3 || parts[1] != "bin" || parts[2] != "az" {
			continue
		}
		if _, err = exec.LookPath(path); err == nil {
			return path, prefix
		}
	}
	return "", ""
}

// Configure just this child. Finder may lack the certificate settings used by a terminal.
func azureEnvironment(prefix string) []string {
	env := []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "AZURE_CORE_COLLECT_TELEMETRY=no"}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case "AZURE_CLI_DISABLE_CONNECTION_VERIFICATION", "PATH", "AZURE_CORE_COLLECT_TELEMETRY":
			continue
		}
		env = append(env, entry)
	}
	if os.Getenv("REQUESTS_CA_BUNDLE") != "" || os.Getenv("CURL_CA_BUNDLE") != "" {
		return env
	}
	bundle := os.Getenv("SSL_CERT_FILE")
	if bundle == "" {
		bundle = filepath.Join(prefix, "etc", "ca-certificates", "cert.pem")
		if path, err := filepath.EvalSymlinks(bundle); err != nil || path != bundle {
			return env
		}
		info, err := os.Lstat(bundle)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Size() == 0 {
			return env
		}
	}
	return append(env, "REQUESTS_CA_BUNDLE="+bundle)
}

func azureFailure(diagnostic []byte) error {
	message := strings.ToLower(string(diagnostic))
	if strings.Contains(message, "certificate_verify_failed") || strings.Contains(message, "certificate verify failed") {
		return model.Fail("certificate", "Azure CLI could not verify the Microsoft sign-in certificate. Check your VPN or trusted CA bundle, then retry.")
	}
	return model.Fail("external_login_required", "Azure CLI could not retrieve an AKS token. Check your CLI session and network, then retry.")
}
