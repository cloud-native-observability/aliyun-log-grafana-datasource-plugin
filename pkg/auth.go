package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	sls "github.com/aliyun/aliyun-log-go-sdk"
	"github.com/aliyun/credentials-go/credentials/providers"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
)

const (
	AuthTypeAK         = "ak"
	AuthTypeECSRAMRole = "ecs_ram_role"
	AuthTypeRRSA       = "rrsa"

	defaultSTSDurationSeconds = 3600
	minSTSDurationSeconds     = 900
	maxSTSDurationSeconds     = 43200

	defaultRRSATokenFile = "/var/run/secrets/ack.alibaba-inc.com/rrsa-tokens/token"
	rrsaRoleSessionName  = "grafana-sls-datasource"
)

// providerChain resolves credentials from the configured provider first, then
// from the standard external chain (env vars, profile file, instance role).
type providerChain struct {
	mu        sync.Mutex
	providers []providers.CredentialsProvider
}

func (c *providerChain) GetCredentials() (sls.Credentials, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	errs := make([]string, 0, len(c.providers))
	for _, p := range c.providers {
		cred, err := p.GetCredentials()
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", p.GetProviderName(), err))
			continue
		}
		if cred == nil || cred.AccessKeyId == "" || cred.AccessKeySecret == "" {
			errs = append(errs, fmt.Sprintf("%s: empty credentials", p.GetProviderName()))
			continue
		}
		return sls.Credentials{
			AccessKeyID:     cred.AccessKeyId,
			AccessKeySecret: cred.AccessKeySecret,
			SecurityToken:   cred.SecurityToken,
		}, nil
	}
	return sls.Credentials{}, fmt.Errorf("no credentials available from provider chain: %s", strings.Join(errs, "; "))
}

type failedProvider struct {
	name string
	err  error
}

func (p failedProvider) GetCredentials() (*providers.Credentials, error) { return nil, p.err }
func (p failedProvider) GetProviderName() string                         { return p.name }

var credentialsProviders sync.Map

func effectiveAuthType(authType string) string {
	authType = strings.ToLower(strings.TrimSpace(authType))
	if authType == "" {
		return AuthTypeAK
	}
	return authType
}

// credentialsProviderFor returns a cached provider for instance-based auth modes
// so STS credentials survive across queries; AK mode keeps the original behavior.
func credentialsProviderFor(config *LogSource) (sls.CredentialsProvider, error) {
	if effectiveAuthType(config.AuthType) == AuthTypeAK {
		return newSLSCredentialsProvider(config)
	}

	key := config.credentialsCacheKey()
	if provider, ok := credentialsProviders.Load(key); ok {
		return provider.(sls.CredentialsProvider), nil
	}

	provider, err := newSLSCredentialsProvider(config)
	if err != nil {
		return nil, err
	}
	actual, _ := credentialsProviders.LoadOrStore(key, provider)
	return actual.(sls.CredentialsProvider), nil
}

func (c *LogSource) credentialsCacheKey() string {
	return strings.Join([]string{
		effectiveAuthType(c.AuthType),
		c.Endpoint,
		strings.TrimSpace(c.RamRoleName),
		strings.TrimSpace(c.RrsaRoleArn),
		strings.TrimSpace(c.RrsaOidcProviderArn),
		strings.TrimSpace(c.RrsaTokenFilePath),
		strconv.Itoa(c.StsDurationSeconds),
	}, "\x00")
}

func newSLSCredentialsProvider(config *LogSource) (sls.CredentialsProvider, error) {
	switch effectiveAuthType(config.AuthType) {
	case AuthTypeAK:
		if config.AccessKeyId == "" || config.AccessKeySecret == "" {
			return nil, errors.New(`authType "ak" requires AccessKeyID and AccessKeySecret`)
		}
		return sls.NewStaticCredentialsProvider(config.AccessKeyId, config.AccessKeySecret, ""), nil
	case AuthTypeECSRAMRole:
		chain := &providerChain{}
		provider, err := buildECSRAMRoleProvider(config)
		if err != nil {
			chain.providers = append(chain.providers, failedProvider{name: AuthTypeECSRAMRole, err: err})
		} else {
			chain.providers = append(chain.providers, provider)
		}
		chain.providers = append(chain.providers, providers.NewDefaultCredentialsProvider())
		logProviderChain(AuthTypeECSRAMRole, chain)
		return chain, nil
	case AuthTypeRRSA:
		chain := &providerChain{}
		provider, err := buildRRSAProvider(config)
		if err != nil {
			chain.providers = append(chain.providers, failedProvider{name: AuthTypeRRSA, err: err})
		} else {
			chain.providers = append(chain.providers, provider)
		}
		chain.providers = append(chain.providers, providers.NewDefaultCredentialsProvider())
		logProviderChain(AuthTypeRRSA, chain)
		return chain, nil
	default:
		return nil, fmt.Errorf("unsupported authType %q; supported values: %s, %s, %s",
			config.AuthType, AuthTypeAK, AuthTypeECSRAMRole, AuthTypeRRSA)
	}
}

func buildECSRAMRoleProvider(config *LogSource) (providers.CredentialsProvider, error) {
	return providers.NewECSRAMRoleCredentialsProviderBuilder().
		WithRoleName(strings.TrimSpace(config.RamRoleName)).
		Build()
}

func buildRRSAProvider(config *LogSource) (providers.CredentialsProvider, error) {
	builder := providers.NewOIDCCredentialsProviderBuilder().
		WithRoleSessionName(rrsaRoleSessionName).
		WithDurationSeconds(normalizeSTSDuration(config.StsDurationSeconds))

	if roleArn := strings.TrimSpace(config.RrsaRoleArn); roleArn != "" {
		builder.WithRoleArn(roleArn)
	}
	if providerArn := strings.TrimSpace(config.RrsaOidcProviderArn); providerArn != "" {
		builder.WithOIDCProviderARN(providerArn)
	}
	if tokenFile := strings.TrimSpace(config.RrsaTokenFilePath); tokenFile != "" {
		builder.WithOIDCTokenFilePath(tokenFile)
	} else if os.Getenv("ALIBABA_CLOUD_OIDC_TOKEN_FILE") == "" {
		if _, err := os.Stat(defaultRRSATokenFile); err == nil {
			builder.WithOIDCTokenFilePath(defaultRRSATokenFile)
		}
	}

	return builder.Build()
}

func normalizeSTSDuration(seconds int) int {
	if seconds == 0 {
		return defaultSTSDurationSeconds
	}
	if seconds < minSTSDurationSeconds {
		return minSTSDurationSeconds
	}
	if seconds > maxSTSDurationSeconds {
		return maxSTSDurationSeconds
	}
	return seconds
}

func logProviderChain(authType string, chain *providerChain) {
	names := make([]string, 0, len(chain.providers))
	for _, provider := range chain.providers {
		names = append(names, provider.GetProviderName())
	}
	log.DefaultLogger.Debug("credentials provider chain created", "authType", authType, "providers", strings.Join(names, ","))
}
