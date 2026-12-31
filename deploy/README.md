# 部署示例

本目录下的文件都是**脱敏后的模板**，服务器 IP、root 密码、真实 OAuth 密钥、真实域名均已剔除，
请按自己的环境替换后再使用。

| 文件 | 放到哪里 | 说明 |
| --- | --- | --- |
| `nginx.conf.example` | 宝塔站点配置 / `/etc/nginx/conf.d/` | 站点 80/443，静态首页 + `/api/`、`/sbapi/` 反代到 8787 |
| `scorebot-web.service` | `/etc/systemd/system/scorebot-web.service` | systemd 单元，OAuth 密钥走 `EnvironmentFile` |
| `oauth.env.example` | `/opt/scorebot/oauth.env`（权限 600） | OAuth 配置，替换成自己的 client id / secret |

## 部署步骤

```bash
# 1. 二进制
GOOS=linux GOARCH=amd64 go build -o scorebot .
install -m 0755 scorebot /opt/scorebot/scorebot

# 2. 会话签名密钥与凭据加密密钥（务必自备，不要复用示例）
head -c 32 /dev/urandom | base64 > /opt/scorebot/session.key
head -c 32 /dev/urandom | base64 > /opt/scorebot/cred.key
chmod 600 /opt/scorebot/session.key /opt/scorebot/cred.key

# 3. OAuth 配置
cp deploy/oauth.env.example /opt/scorebot/oauth.env
chmod 600 /opt/scorebot/oauth.env
$EDITOR /opt/scorebot/oauth.env

# 4. systemd
cp deploy/scorebot-web.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now scorebot-web
systemctl status scorebot-web

# 5. 前端
cp web/index.html web/exam.html web/theme.css web/favicon* web/logo.svg <站点根目录>/

# 6. nginx 反代（替换域名后）
cp deploy/nginx.conf.example /etc/nginx/conf.d/grade.conf
nginx -t && systemctl reload nginx
```

## 注意事项

- 后端只监听 `127.0.0.1:8787`，**不要**直接暴露到公网，必须走 nginx + HTTPS。
- 会话 Cookie 使用 HMAC-SHA256 签名，密钥来自 `SESSION_KEY_FILE`；密钥丢失会强制所有人重新登录。
- 如果前面挂了 CDN（Cloudflare / EdgeOne 等），改动后端路由前缀后要记得刷新缓存，
  这也是本项目同时注册 `/api/` 与 `/sbapi/` 两个前缀的原因。
- OAuth 账户的七天学堂凭据：启用零知识保护后，服务器只保存浏览器用主密码（PBKDF2-SHA256 + AES-256-GCM）加密的密文，磁盘上不再有明文或可被服务器密钥解开的密码；旧版账号仍以 `cred.key` 加密，设置页可迁移。`data.json`、`cred.key` 等文件已列入 `.gitignore`，切勿提交到仓库。
- 访客模式不需要本平台账号：浏览器直连七天学堂官方接口（`szone-my.7net.cc/login`）用账号密码换短期 token，账号密码只保存在浏览器 `localStorage` 不经过本站服务器；服务端通过 `X-Guest-Token` 请求头接收 token，仅在进程内存临时保存（不写入 `data.json`，重启或空闲后清理）。
- 分享报告（`/s/<id>`）的快照保存在 `shares.json`（0600，7 天过期，上限 500 条，已加入 `.gitignore`）；隐藏项在写入快照前即被丢弃。
- nginx 需要把 `/s/<id>` 重写到 `/exam.html`（见 `nginx.conf.example`），否则分享短链打不开。
