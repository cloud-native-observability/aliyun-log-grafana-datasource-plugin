package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

// Exercises the no-AK credential chain end to end against a local SLS endpoint:
// the ECS provider is disabled, so the external chain (fake env credentials)
// supplies an STS token and the SLS client must sign the request with it.
func TestCheckHealthSignsRequestWithExternalChainCredentials(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ECS_METADATA_DISABLED", "true")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "smoke-access-key-id")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "smoke-access-key-secret")
	t.Setenv("ALIBABA_CLOUD_SECURITY_TOKEN", "smoke-security-token")
	t.Setenv("ALIBABA_CLOUD_ECS_METADATA", "")
	t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN_FILE", "")
	t.Setenv("ALIBABA_CLOUD_OIDC_PROVIDER_ARN", "")
	t.Setenv("ALIBABA_CLOUD_ROLE_ARN", "")
	t.Setenv("ALIBABA_CLOUD_CREDENTIALS_URI", "")

	var sawAuthorization, sawSecurityToken bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuthorization = sawAuthorization || r.Header.Get("Authorization") != ""
		sawSecurityToken = sawSecurityToken || r.Header.Get("x-acs-security-token") != ""
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"projectName":"smoke","status":"Normal","region":"cn-hangzhou"}`))
	}))
	defer srv.Close()

	settings := &backend.DataSourceInstanceSettings{
		ID:                      990002,
		UID:                     "smoke",
		Name:                    "smoke",
		URL:                     strings.TrimPrefix(srv.URL, "http://"),
		JSONData:                []byte(`{"project":"smoke","authType":"ecs_ram_role"}`),
		DecryptedSecureJSONData: map[string]string{},
	}

	ds := &SlsDatasource{}
	res, err := ds.CheckHealth(context.Background(), &backend.CheckHealthRequest{
		PluginContext: backend.PluginContext{DataSourceInstanceSettings: settings},
	})
	if err != nil {
		t.Fatalf("CheckHealth returned error: %v", err)
	}
	if res.Status != backend.HealthStatusOk {
		t.Fatalf("health status %v: %s", res.Status, res.Message)
	}
	if !sawAuthorization {
		t.Fatal("expected an Authorization header on the SLS request")
	}
	if !sawSecurityToken {
		t.Fatal("expected an x-acs-security-token header on the SLS request")
	}
}
