/*
Purpose: Exercise direct AKS authentication without accessing a cloud account.
Used by: macOS guard regression tests.
Responsibilities: Check fixed arguments, cancellation and token handling.
Important: The injected runner returns synthetic credentials only.
*/
package trust

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sandjaie/KubeSift/internal/config"
)

func TestAzureSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	file := filepath.Join(home, ".kube", "config")
	if err := os.Mkdir(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	fixture := `apiVersion: v1
kind: Config
clusters:
- name: c
  cluster: {server: "https://fixture.westeurope.azmk8s.io:443", certificate-authority-data: Zml4dHVyZQ==}
users:
- name: u
  user:
    exec:
      apiVersion: client.authentication.k8s.io/v1beta1
      command: kubelogin
      interactiveMode: IfAvailable
      args: [get-token, --login, azurecli, --server-id, ` + config.AKSAudience + `]
contexts:
- name: fixture
  context: {cluster: c, user: u}
`
	if err := os.WriteFile(file, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := config.Load([]string{file})
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Resolve("fixture")
	if err != nil {
		t.Fatal(err)
	}
	r = r.WithSource("default")
	if !r.StandardAKS() {
		t.Fatal("default AKS configuration missed")
	}
	g := NewGuard(nil)
	g.now = func() time.Time { return time.Unix(1000, 0) }
	calls := 0
	output := `{"accessToken":"fixture","expires_on":1100}`
	g.runner = func(ctx context.Context, path string, args, env []string) ([]byte, error) {
		calls++
		if path != "/opt/homebrew/bin/az" || strings.Join(args, " ") != "account get-access-token --resource "+config.AKSAudience+" --output json --only-show-errors" || env != nil {
			t.Fatal("unexpected command")
		}
		return []byte(output), nil
	}
	if g.Check(r) != nil || calls != 0 {
		t.Fatal("selection must not require approval or run helpers during checks")
	}
	cfg, err := g.Authenticate(context.Background(), r)
	if err != nil || cfg.ExecProvider != nil || cfg.BearerToken != "fixture" || calls != 1 {
		t.Fatalf("token retrieval failed: %v", err)
	}
	for _, dest := range []string{"https://other.azmk8s.io", "http://fixture.westeurope.azmk8s.io:443"} {
		req, err := http.NewRequest(http.MethodGet, dest, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := cfg.WrapTransport(nil).RoundTrip(req); err == nil {
			t.Fatal("cross-origin request allowed")
		}
	}
	output = `{"accessToken":"fixture","expires_on":999}`
	if _, err := g.Authenticate(context.Background(), r); err == nil {
		t.Fatal("expired response accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := g.Authenticate(ctx, r); err == nil {
		t.Fatal("cancellation ignored")
	}
	if g.Check(r.WithSource("added")) == nil {
		t.Fatal("imported config skipped trust")
	}
}

func TestHomebrewAzureCLI(t *testing.T) {
	for _, target := range []string{"bin/az", "Cellar/other/1/bin/az", "Cellar/azure-cli/1/bin/az"} {
		t.Run(target, func(t *testing.T) {
			prefix, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(prefix, "bin", "az")
			path := filepath.Join(prefix, target)
			for _, p := range []string{link, path} {
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, []byte("fixture"), 0700); err != nil {
				t.Fatal(err)
			}
			if link != path {
				if err := os.Symlink(path, link); err != nil {
					t.Fatal(err)
				}
			}
			want := ""
			if target == "Cellar/azure-cli/1/bin/az" {
				want = path
			}
			if got, root := homebrewAzureCLI(prefix); got != want || (got != "" && root != prefix) {
				t.Fatalf("resolved %q, wanted %q", got, want)
			}
		})
	}
}

func TestAzureChildTrust(t *testing.T) {
	prefix, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(prefix, "etc", "ca-certificates", "cert.pem")
	if err := os.MkdirAll(filepath.Dir(bundle), 0700); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"REQUESTS_CA_BUNDLE", "CURL_CA_BUNDLE", "SSL_CERT_FILE"} {
		t.Setenv(key, "")
	}
	t.Setenv("AZURE_CLI_DISABLE_CONNECTION_VERIFICATION", "1")
	check := func(want string) {
		t.Helper()
		got := ""
		for _, entry := range azureEnvironment(prefix) {
			if strings.HasPrefix(entry, "AZURE_CLI_DISABLE_CONNECTION_VERIFICATION=") {
				t.Fatal("TLS bypass inherited")
			}
			if value, ok := strings.CutPrefix(entry, "REQUESTS_CA_BUNDLE="); ok {
				got = value
			}
		}
		if got != want {
			t.Fatalf("child bundle %q, want %q", got, want)
		}
	}
	check("")
	if err := os.WriteFile(bundle, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	check(bundle)
	if os.Getenv("REQUESTS_CA_BUNDLE") != "" {
		t.Fatal("modified parent trust")
	}
	t.Setenv("SSL_CERT_FILE", "/explicit.pem")
	check("/explicit.pem")
	t.Setenv("CURL_CA_BUNDLE", "/curl.pem")
	check("")
	t.Setenv("REQUESTS_CA_BUNDLE", "/requests.pem")
	check("/requests.pem")
	for _, key := range []string{"REQUESTS_CA_BUNDLE", "CURL_CA_BUNDLE", "SSL_CERT_FILE"} {
		t.Setenv(key, "")
	}
	if err := os.Chmod(bundle, 0666); err != nil {
		t.Fatal(err)
	}
	check("")
	if err := os.Rename(bundle, bundle+".other"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(bundle+".other", 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bundle+".other", bundle); err != nil {
		t.Fatal(err)
	}
	check("")
}

func TestAzureErrorRedaction(t *testing.T) {
	for _, msg := range []string{"[SSL: CERTIFICATE_VERIFY_FAILED] private-detail", "private-detail certificate verify failed", "other private-detail"} {
		err := azureFailure([]byte(msg))
		if strings.Contains(err.Error(), "private-detail") || strings.Contains(err.Error(), "certificate") != !strings.HasPrefix(msg, "other") {
			t.Fatalf("wrong diagnosis %v", err)
		}
	}
}
