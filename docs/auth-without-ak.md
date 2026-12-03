# 无 AK 认证（xuanji 定制）使用与验证

本文档对应 xuanji 分支对 `aliyun-log-service-datasource` 的定制：在保留原有静态 AK 模式的前提下，新增 **ECS RAM 角色** 与 **RRSA（ACK OIDC）** 两种无 AK 认证方式。适用于部署在 ECS / ACK 上、受「自部署 Grafana 不使用 AK」规范约束的实例。

## 1. 认证模式与字段

配置路径：Grafana → Configuration → Data sources → 新建/编辑 SLS 数据源 → `Auth mode` /「认证方式」。

| 认证方式 | `authType` | 必需字段 | 凭证来源 |
|---|---|---|---|
| AK（默认） | `ak` | AccessKeyID、AccessKeySecret | 数据源 secureJsonData，行为与 v2.39 一致 |
| ECS RAM 角色 | `ecs_ram_role` | 无（可选 RAM 角色名） | ECS 实例元数据 `http://100.100.100.200/latest/meta-data/ram/security-credentials/` |
| RRSA | `rrsa` | 无（可覆盖 Role ARN / OIDC Provider ARN / Token 文件 / 时长） | ACK 注入的 OIDC 令牌 + STS `AssumeRoleWithOIDC` |

字段（均为 `jsonData`，不含任何密钥）：

| 字段 | 适用模式 | 说明 |
|---|---|---|
| `authType` | 全部 | 留空等价于 `ak` |
| `ramRoleName` | `ecs_ram_role` | 留空时依次使用 `ALIBABA_CLOUD_ECS_METADATA` 环境变量或元数据服务返回的角色 |
| `rrsaRoleArn` | `rrsa` | 留空时使用 `ALIBABA_CLOUD_ROLE_ARN` |
| `rrsaOidcProviderArn` | `rrsa` | 留空时使用 `ALIBABA_CLOUD_OIDC_PROVIDER_ARN` |
| `rrsaTokenFilePath` | `rrsa` | 留空时使用 `ALIBABA_CLOUD_OIDC_TOKEN_FILE`；若均未设置且默认路径存在，则使用 `/var/run/secrets/ack.alibaba-inc.com/rrsa-tokens/token` |
| `stsDurationSeconds` | `rrsa` | `AssumeRoleWithOIDC` 会话时长，900–43200 秒，默认 3600 |

## 2. 后端凭证链行为

1. `ak`：与 v2.39 完全一致，使用 `sls.NewStaticCredentialsProvider`；缺少 AK/SK 时健康检查直接报错。
2. `ecs_ram_role`：优先使用 ECS 元数据 provider（支持 IMDSv2 token，失败时回退 IMDSv1）；失败后回退标准外部凭证链。
3. `rrsa`：优先使用 OIDC provider（`AssumeRoleWithOIDC`，自动在过期前刷新）；构建失败或取不到凭证时回退标准外部凭证链。
4. 标准外部凭证链由 `credentials-go` 提供：环境变量（`ALIBABA_CLOUD_ACCESS_KEY_ID`/`ALIBABA_CLOUD_ACCESS_KEY_SECRET`/`ALIBABA_CLOUD_SECURITY_TOKEN`）、CLI profile、`~/.alibabacloud/credentials`、ECS 元数据、`ALIBABA_CLOUD_CREDENTIALS_URI`。
5. provider 按数据源认证配置缓存复用，避免每次查询都请求 STS；配置变更会自动使用新的 provider。
6. 凭证仅保存在进程内，不写入日志、不回显；错误信息只包含 provider 名称与错误原因。

> 无 AK 模式下「STS 免登跳转」（`RoleArn` 字段）不可用：跳转接口会退化为普通 SLS 控制台地址；免登跳转仍依赖 AK 模式。
>
> 在配置页把已有数据源切换为无 AK 模式会清空已保存的 AccessKeyID/AccessKeySecret；切回 AK 模式需重新录入。

## 3. 权限配置

### 3.1 ECS RAM 角色

1. 为 ECS 实例（或 ACK 节点）绑定 RAM 角色；ACK 自建集群节点通常已有 worker 角色（`KubernetesWorkerRole-*`），但默认无任何策略。
2. 为该角色授予 SLS 只读权限：推荐系统策略 `AliyunLogReadOnlyAccess`；如需收敛，可自定义策略（至少覆盖 `log:GetProject`、`log:ListLogStores`、`log:GetLogStoreLogs`，并按 project 收敛资源）。
3. 数据源选择 `ECS RAM 角色`，RAM 角色名可留空自动发现。

注意：节点角色权限粒度是「节点上所有 Pod」，安全边界较弱；生产建议使用 RRSA。

### 3.2 RRSA（ACK OIDC）

1. 在 ACK 集群启用 RRSA（控制台「集群信息 → 安全 → RRSA」），ACK 会创建 OIDC 提供商 `ack-rrsa-<cluster-id>`。
2. 创建 RAM 角色，信任策略使用 OIDC 提供商并限定 namespace/serviceaccount，例如：

   ```json
   {
     "Version": "1",
     "Statement": [
       {
         "Effect": "Allow",
         "Action": "sts:AssumeRole",
         "Principal": {
           "Federated": ["acs:ram::<account-id>:oidc-provider/ack-rrsa-<cluster-id>"]
         },
         "Condition": {
           "StringEquals": {
             "oidc:sub": "system:serviceaccount:<grafana-namespace>:<grafana-serviceaccount>"
           }
         }
       }
     ]
   }
   ```

3. 为该角色授予 SLS 只读权限（同 3.1）。
4. 为 Grafana 的 ServiceAccount 增加注解并重启 Pod，ACK 会注入环境变量与 token 文件：

   ```yaml
   metadata:
     annotations:
       pod-identity.alibabacloud.com/role-name: <ram-role-name>
   ```

5. 数据源选择 `RRSA`；Role ARN / OIDC Provider ARN / Token 文件均可留空（使用 ACK 注入的 `ALIBABA_CLOUD_*`），也可显式填写。

## 4. 构建与静态检查

```bash
# 后端（注意：主包目录名为 pkg，直接 go build ./... 会与目录名冲突，用 -o 指定输出）
go test ./...
go build -o /tmp/gpx_log-service-datasource ./...

# 前端（Node 24 + @grafana/toolkit 9.1.2 需忽略 engines，并开启 legacy OpenSSL）
yarn install --frozen-lockfile --ignore-engines
NODE_OPTIONS=--openssl-legacy-provider yarn build
ls -l dist/module.js dist/plugin.json dist/gpx_log-service-datasource_linux_amd64
```

`yarn build` 末尾会执行 `mage`，产出 6 个平台的后端二进制到 `dist/`。

## 5. 手工验证（可执行）

以下命令不打印任何 AK/SK/STS token；请勿把完整元数据响应、token 文件内容贴到终端或日志。

### 5.1 本地 Grafana 挂载插件

```bash
# 1) 准备插件目录（使用构建产物 dist）
mkdir -p /opt/grafana/plugins/aliyun-log-service-datasource
cp -r dist/. /opt/grafana/plugins/aliyun-log-service-datasource/

# 2) grafana.ini 允许加载未签名插件
# [plugins]
# allow_loading_unsigned_plugins = aliyun-log-service-datasource

# 3) 启动 Grafana 8.2.7 后确认插件已加载（需管理员登录）
curl -s -u "$GF_ADMIN_USER:$GF_ADMIN_PASSWORD" \
  http://127.0.0.1:3000/api/plugins/aliyun-log-service-datasource/settings \
  | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("id"), d.get("enabled"))'
```

在数据源编辑页应看到「认证方式」单选项；切换到 `ECS RAM 角色`/`RRSA` 时只显示对应字段，AK 字段隐藏。

### 5.2 ECS RAM 角色

```bash
# 仅输出角色名，不打印凭证
curl -s http://100.100.100.200/latest/meta-data/ram/security-credentials/

# 仅输出 Code=Success，确认元数据可签发 STS（不要 cat 完整响应）
curl -s http://100.100.100.200/latest/meta-data/ram/security-credentials/<role-name> \
  | python3 -c 'import json,sys; print(json.load(sys.stdin).get("Code"))'
```

创建无 AK 数据源并触发健康检查（示例使用 API，URL/Project 按需替换）：

```bash
curl -s -u "$GF_ADMIN_USER:$GF_ADMIN_PASSWORD" -X POST http://127.0.0.1:3000/api/datasources \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "sls-no-ak-ecs",
    "type": "aliyun-log-service-datasource",
    "access": "proxy",
    "url": "cn-hangzhou.log.aliyuncs.com",
    "jsonData": {"project": "<project>", "authType": "ecs_ram_role", "ramRoleName": "<role-name>"},
    "secureJsonData": {}
  }'

# 健康检查（Grafana 8.x 支持）：status 应为 OK
curl -s -u "$GF_ADMIN_USER:$GF_ADMIN_PASSWORD" \
  http://127.0.0.1:3000/api/datasources/uid/<uid>/health
```

### 5.3 RRSA

```bash
# 仅打印环境变量名，确认 ACK 注入
env | cut -d= -f1 | grep '^ALIBABA_CLOUD_'

# 确认 token 文件可读（不打印内容）
test -r "$ALIBABA_CLOUD_OIDC_TOKEN_FILE" && echo token-file-readable

# 确认 STS 端点可达（只看 HTTP 状态码）
curl -s -o /dev/null -w '%{http_code}\n' https://sts.aliyuncs.com
```

数据源配置 `authType=rrsa`（字段可留空），健康检查同上。

### 5.4 验证签名请求与数据返回

```bash
# 健康检查通过后，直接触发一次日志查询（会走后端 STS 签名）
curl -s -u "$GF_ADMIN_USER:$GF_ADMIN_PASSWORD" -X POST http://127.0.0.1:3000/api/ds/query \
  -H 'Content-Type: application/json' \
  -d '{
    "from": "now-15m", "to": "now",
    "queries": [{
      "refId": "A",
      "datasource": {"type": "aliyun-log-service-datasource", "uid": "<uid>"},
      "query": "* | select count(*) as c",
      "type": "all",
      "logstore": "<logstore>",
      "logsPerPage": 10,
      "currentPage": 1
    }]
  }' | python3 -m json.tool | head -40
```

同时在 Grafana 服务日志中确认无 `SignatureDoesNotMatch`/`InvalidAccessKeyId`；面板查询应返回数据帧。

### 5.5 确认无 AK 落库

```bash
# jsonData 应包含 authType 等字段；secureJsonFields 不应出现 accessKeyId/accessKeySecret
curl -s -u "$GF_ADMIN_USER:$GF_ADMIN_PASSWORD" \
  http://127.0.0.1:3000/api/datasources/uid/<uid> \
  | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("jsonData")); print(sorted((d.get("secureJsonFields") or {}).keys()))'
```

## 6. 排障

| 现象 | 排查方向 |
|---|---|
| `no credentials available from provider chain` | 查看错误中各 provider 原因：ECS 元数据不可达 / RRSA 字段缺失 / 外部链为空 |
| ECS 模式报元数据超时 | Pod/主机是否在 ECS 上；`100.100.100.200` 是否可达；实例是否绑定 RAM 角色 |
| RRSA 报 `AssumeRoleWithOIDC` 失败 | Role ARN / OIDC Provider ARN / token 文件是否匹配；信任策略 `oidc:sub` 是否与 ServiceAccount 一致 |
| SLS 返回 403 `Unauthorized` | 角色是否授予 SLS 只读权限；project/logstore 是否在授权范围 |
| SLS 返回 401/签名错误 | 检查是否误选了 AK 模式且未填写 AK；确认 Region 与 Endpoint 匹配（V4 签名） |
| 健康检查 OK 但面板无数据 | 查询语句/时间范围/索引；与 AK 模式同数据源对比验证 |

## 7. 安全约束

- 配置与文档中不得出现真实 AK/SK/token；验证命令只输出角色名、`Code`、环境变量名等非敏感信息。
- 后端不打印凭证；provider 错误信息不含密钥。
- 建议优先 RRSA（角色精确绑定 ServiceAccount）；ECS 节点角色仅作为过渡方案。