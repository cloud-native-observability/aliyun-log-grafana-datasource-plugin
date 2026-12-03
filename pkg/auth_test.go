package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aliyun/credentials-go/credentials/providers"
)

type fakeProvider struct {
	name string
	cred *providers.Credentials
	err  error
}

func (f fakeProvider) GetCredentials() (*providers.Credentials, error) { return f.cred, f.err }
func (f fakeProvider) GetProviderName() string                         { return f.name }

func TestEffectiveAuthType(t *testing.T) {
	cases := map[string]string{
		"":              AuthTypeAK,
		"AK":            AuthTypeAK,
		" ecs_ram_role": AuthTypeECSRAMRole,
		"RRSA":          AuthTypeRRSA,
	}
	for input, expected := range cases {
		if actual := effectiveAuthType(input); actual != expected {
			t.Errorf("effectiveAuthType(%q) = %q, want %q", input, actual, expected)
		}
	}
}

func TestCredentialsProviderAK(t *testing.T) {
	provider, err := newSLSCredentialsProvider(&LogSource{AccessKeyId: "test-id", AccessKeySecret: "test-secret"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	cred, err := provider.GetCredentials()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cred.AccessKeyID != "test-id" || cred.AccessKeySecret != "test-secret" {
		t.Fatalf("unexpected credentials: %+v", cred)
	}
}

func TestCredentialsProviderAKMissingKeys(t *testing.T) {
	if _, err := newSLSCredentialsProvider(&LogSource{}); err == nil {
		t.Fatal("expected error for missing AK/SK")
	}
}

func TestCredentialsProviderUnknownAuthType(t *testing.T) {
	_, err := newSLSCredentialsProvider(&LogSource{AuthType: "instance_profile"})
	if err == nil || !strings.Contains(err.Error(), "unsupported authType") {
		t.Fatalf("expected unsupported authType error, got %v", err)
	}
}

func TestProviderChainFallback(t *testing.T) {
	chain := &providerChain{providers: []providers.CredentialsProvider{
		fakeProvider{name: "broken", err: errors.New("boom")},
		fakeProvider{name: "empty", cred: &providers.Credentials{}},
		fakeProvider{name: "ok", cred: &providers.Credentials{
			AccessKeyId:     "id",
			AccessKeySecret: "secret",
			SecurityToken:   "token",
		}},
	}}

	cred, err := chain.GetCredentials()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cred.AccessKeyID != "id" || cred.AccessKeySecret != "secret" || cred.SecurityToken != "token" {
		t.Fatalf("unexpected credentials: %+v", cred)
	}
}

func TestProviderChainAllFailed(t *testing.T) {
	chain := &providerChain{providers: []providers.CredentialsProvider{
		fakeProvider{name: "first", err: errors.New("first error")},
		fakeProvider{name: "second", err: errors.New("second error")},
	}}

	_, err := chain.GetCredentials()
	if err == nil {
		t.Fatal("expected error when all providers fail")
	}
	if !strings.Contains(err.Error(), "first") || !strings.Contains(err.Error(), "second") {
		t.Fatalf("error should include each provider failure, got %v", err)
	}
}

func TestNormalizeSTSDuration(t *testing.T) {
	cases := map[int]int{
		0:     defaultSTSDurationSeconds,
		1:     minSTSDurationSeconds,
		899:   minSTSDurationSeconds,
		900:   900,
		3600:  3600,
		43200: maxSTSDurationSeconds,
		86400: maxSTSDurationSeconds,
	}
	for input, expected := range cases {
		if actual := normalizeSTSDuration(input); actual != expected {
			t.Errorf("normalizeSTSDuration(%d) = %d, want %d", input, actual, expected)
		}
	}
}

func TestBuildECSRAMRoleProvider(t *testing.T) {
	provider, err := buildECSRAMRoleProvider(&LogSource{RamRoleName: "grafana-role"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if provider.GetProviderName() != AuthTypeECSRAMRole {
		t.Fatalf("unexpected provider name: %s", provider.GetProviderName())
	}
}

func TestBuildRRSAProviderRequiresConfig(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ROLE_ARN", "")
	t.Setenv("ALIBABA_CLOUD_OIDC_PROVIDER_ARN", "")
	t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN_FILE", "")

	if _, err := buildRRSAProvider(&LogSource{AuthType: AuthTypeRRSA}); err == nil {
		t.Fatal("expected error when RRSA config and env vars are empty")
	}
}

func TestBuildRRSAProviderWithConfig(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ROLE_ARN", "")
	t.Setenv("ALIBABA_CLOUD_OIDC_PROVIDER_ARN", "")
	t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN_FILE", "")

	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("dummy-token"), 0600); err != nil {
		t.Fatalf("write token file: %v", err)
	}

	provider, err := buildRRSAProvider(&LogSource{
		AuthType:            AuthTypeRRSA,
		RrsaRoleArn:         "acs:ram::1234567890123456:role/grafana-role",
		RrsaOidcProviderArn: "acs:ram::1234567890123456:oidc-provider/ack-rrsa-demo",
		RrsaTokenFilePath:   tokenFile,
		StsDurationSeconds:  1200,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if provider.GetProviderName() == "" {
		t.Fatal("expected a provider name")
	}
}

func TestCredentialsProviderCacheForNonAK(t *testing.T) {
	config := &LogSource{
		AuthType:    AuthTypeECSRAMRole,
		Endpoint:    "cn-hangzhou.log.aliyuncs.com",
		RamRoleName: "grafana-role",
	}

	first, err := credentialsProviderFor(config)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	second, err := credentialsProviderFor(config)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first != second {
		t.Fatal("expected the provider to be cached for identical config")
	}
}
