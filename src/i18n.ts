import { config } from '@grafana/runtime';

type Language = 'en' | 'zh';

const en = {
  authType: 'Auth mode',
  authTypeTooltip: 'Backend credential source. AK keeps the existing static AccessKey behavior.',
  authTypeAk: 'AK',
  authTypeEcs: 'ECS RAM Role',
  authTypeRrsa: 'RRSA (ACK OIDC)',
  akHint: 'Uses the AccessKeyID/AccessKeySecret below (default, existing datasources keep working).',
  ecsHint:
    'The backend obtains an STS token from the ECS metadata service (100.100.100.200) with the instance RAM role. The instance or node role needs SLS read permissions.',
  rrsaHint:
    'The backend exchanges the ACK RRSA OIDC token for an STS token (AssumeRoleWithOIDC). Empty fields fall back to the ALIBABA_CLOUD_* environment variables injected by ACK.',
  ramRoleName: 'RAM role name',
  ramRoleNameTooltip:
    'RAM role attached to the ECS instance. Leave empty to use ALIBABA_CLOUD_ECS_METADATA or the role returned by the metadata service.',
  rrsaRoleArn: 'Role ARN',
  rrsaRoleArnTooltip: 'RAM role ARN assumed via AssumeRoleWithOIDC. Leave empty to use ALIBABA_CLOUD_ROLE_ARN.',
  rrsaOidcProviderArn: 'OIDC provider ARN',
  rrsaOidcProviderArnTooltip:
    'OIDC provider ARN of the ACK cluster. Leave empty to use ALIBABA_CLOUD_OIDC_PROVIDER_ARN.',
  rrsaTokenFilePath: 'OIDC token file',
  rrsaTokenFilePathTooltip:
    'RRSA token file injected by ACK. Leave empty to use ALIBABA_CLOUD_OIDC_TOKEN_FILE or /var/run/secrets/ack.alibaba-inc.com/rrsa-tokens/token.',
  stsDuration: 'STS duration (seconds)',
  stsDurationTooltip: 'AssumeRoleWithOIDC session duration, 900-43200 seconds. Defaults to 3600.',
  optional: 'optional',
};

const zh: Record<keyof typeof en, string> = {
  authType: '认证方式',
  authTypeTooltip: '后端获取凭证的方式。AK 保持原有静态 AccessKey 行为。',
  authTypeAk: 'AK',
  authTypeEcs: 'ECS RAM 角色',
  authTypeRrsa: 'RRSA（ACK OIDC）',
  akHint: '使用下方 AccessKeyID/AccessKeySecret（默认，存量数据源不受影响）。',
  ecsHint:
    '后端通过 ECS 实例元数据（100.100.100.200）使用实例 RAM 角色获取 STS 凭证；实例或节点角色需具备 SLS 只读权限。',
  rrsaHint:
    '后端使用 ACK RRSA OIDC 令牌换取 STS 凭证（AssumeRoleWithOIDC）；留空字段回退到 ACK 注入的 ALIBABA_CLOUD_* 环境变量。',
  ramRoleName: 'RAM 角色名',
  ramRoleNameTooltip: 'ECS 实例绑定的 RAM 角色名。留空时使用 ALIBABA_CLOUD_ECS_METADATA 或元数据服务返回的角色。',
  rrsaRoleArn: '角色 ARN',
  rrsaRoleArnTooltip: '通过 AssumeRoleWithOIDC 扮演的 RAM 角色 ARN。留空时使用 ALIBABA_CLOUD_ROLE_ARN。',
  rrsaOidcProviderArn: 'OIDC 提供商 ARN',
  rrsaOidcProviderArnTooltip: 'ACK 集群的 OIDC 提供商 ARN。留空时使用 ALIBABA_CLOUD_OIDC_PROVIDER_ARN。',
  rrsaTokenFilePath: 'OIDC 令牌文件',
  rrsaTokenFilePathTooltip:
    'ACK 注入的 RRSA 令牌文件路径。留空时使用 ALIBABA_CLOUD_OIDC_TOKEN_FILE 或 /var/run/secrets/ack.alibaba-inc.com/rrsa-tokens/token。',
  stsDuration: 'STS 时长（秒）',
  stsDurationTooltip: 'AssumeRoleWithOIDC 会话时长，900-43200 秒，默认 3600。',
  optional: '选填',
};

function detectLanguage(): Language {
  const configured = String((config as any)?.language || '').toLowerCase();
  const browser = typeof navigator !== 'undefined' ? navigator.language.toLowerCase() : '';
  return (configured || browser).startsWith('zh') ? 'zh' : 'en';
}

const language = detectLanguage();

export function t(key: keyof typeof en): string {
  return (language === 'zh' ? zh : en)[key];
}
