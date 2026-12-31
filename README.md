# 七天灵堂

> 七天学堂成绩查询 Web 应用：把成绩记录、等第趋势、科目雷达、答题卡与试卷整理成清晰易读的页面。

## 预览

<p align="center">
  <img src="docs/screenshot-login.png" width="30%" alt="登录页">
  &nbsp;
  <img src="docs/screenshot-overview.png" width="66%" alt="成绩总览">
</p>
<p align="center">
  <img src="docs/screenshot-exams.png" width="66%" alt="考试记录">
</p>
<p align="center">
  <img src="docs/screenshot-exam.png" width="72%" alt="考试详情 · 科目雷达图">
</p>
<p align="center">
  <img src="docs/screenshot-share.png" width="72%" alt="分享报告 · 只读分享页（已隐藏个人信息）">
</p>

> 截图为演示数据（示例同学 / 示例市第一中学），非真实账号信息。

Web 版把原来的机器人命令流改成一个网页应用：浏览器里登录、绑定七天学堂账号、看等第趋势和考试记录、进入单场考试查看科目雷达图、答题卡原图、原卷、作文与作答分布。

- 品牌：**七天灵堂**（成绩查询）
- 登录页采用居中卡片，顶部标签在两种登录方式间点击切换（不同时展示）：
  - **访客模式**：免注册，浏览器直接向七天学堂官方接口登录，账号密码只保存在本机浏览器；本站服务器只收到短期查询 token，不接触账号密码
  - **绑定模式（SIBH ID / OAuth 2.0 授权码流）**：首次登录自动创建账户，可保存多个七天学堂账号；凭据用只有你知晓的主密码在浏览器本机加密（零知识保护），服务器只保存密文
- 界面：纯白底 + 靛蓝主色，原生 HTML/CSS/JS，零依赖、无 CDN

## 功能

- **OAuth 登录**：授权码流 + HMAC-SHA256 签名 Cookie 会话，密钥存于服务端文件（600）
- **访客模式（直连七天学堂）**：登录页左栏输入七天学堂账号密码，由浏览器直接 POST 到七天学堂官方登录接口（`szone-my.7net.cc/login`）换取短期 token；凭据只保存在本机浏览器 `localStorage`，本站服务器仅通过 `X-Guest-Token` 请求头接收 token（不落盘，仅进程内存临时保存，重启或空闲后自动清理），全程接触不到账号密码
- **零知识保护（绑定模式）**：绑定账号时须设置主密码（≥8 位），浏览器用 WebCrypto 以 PBKDF2-SHA256（21 万次迭代）+ AES-256-GCM 将账号密码加密后上传，服务器只存密文（`users[uid].vaults`），不保存主密码；每次访问需在本机输入主密码解锁，解密后的凭据仅提交到服务器内存临时保存（2 小时空闲 TTL，锁定 / 退出 / 重启即失效），写入磁盘前一律剥离明文与 token
- **旧版凭据迁移**：升级前用服务器密钥（AES-256-GCM，`enc:v1:` 前缀，密钥在 `/opt/scorebot/cred.key`）加密的账号，在设置页会提示「开启零知识保护」，逐一重新输入账号密码验证后迁移为零知识密文，并清除旧的服务器密钥密文
- **多账号并存**：同一 OAuth 账户可保存多个七天学堂账号，一键切换，不会丢号
- **仅支持七天学堂**：Web 版只保留七天学堂（七天网络）查分平台，不再提供其它平台绑定入口
- **成绩总览**：考试场次、最近得分（含涨跌）、最高分、平均分四个统计卡；趋势图以等第（A–E）为依据，按等第分带着色
- **成长轨迹**：按单科汇总历次考试的等第变化（语文 / 数学 / 英语 / 物理 / 化学 / 生物 / 政治 / 历史 / 地理）；顶部科目标签显示最近等第与较上次升降，切换科目查看等第分带折线图、最近等第、升降档数、最高等第与记录场次，多科大考（月考 / 期末 / 期中等）以大圆点标注，点击圆点可进入该场考试详情
- **考试记录**：列出全部考试与等第；未认领考试区域高度收窄，可一键认领
- **考试详情**（`exam.html`）：顶部总分区展示等第、校内排名比例与总分预估排名（与单科同口径，按校内等第比例与学校总分参考人数估算，非官方名次）；科目卡片按等第着色；3 科及以上时展示科目雷达图（按等第换算）；单科抽屉展示答题卡原扫描图 / 水印版、原卷、作文与选项 / 得分区间分布，答题卡与试卷为横版卡片
- **分享报告**：考试详情页「分享报告」可生成只读分享链接（`/s/<id>`，7 天有效，免登录查看）。生成时可分别隐藏：个人信息（姓名 / 学校 / 年级 / 班级）、答题卡与试卷（答题卡扫描图、原卷、作文作答图片）、排名与人数（排名比例、预估排名、参考人数）；勾选隐藏的内容在服务端直接丢弃，不写入分享快照
- **设置**：零知识凭据库状态（已开启 / 立即锁定 / 迁移旧版凭据）；绑定 / 切换 / 解绑七天学堂账号；解绑后服务器上的账号密码立即清除；错误提示显示在对应输入框附近
- **性能**：用户信息 10 分钟缓存、考试列表缓存复用、单科详情 6 路并发请求、前端按页懒加载、静态资源 30 天缓存

## 目录结构

```text
web_server.go      HTTP 服务与路由（/api/ 与 /sbapi/ 双前缀）
web_auth.go        OAuth 配置、登录回调、会话签名校验
web_guest.go       访客模式：X-Guest-Token 解析、临时登录态、错误文案
web_vault.go       零知识凭据库：密文校验、内存解锁态（2 小时 TTL）、叠加 / 剥离、解锁 / 锁定 / 迁移
guest_store.go     访客内存存储与过期清理（不落盘）
web_api.go         业务接口：exams / exam/detail / exam/subject / profile / bind / unbind / switch / claim
share.go           分享报告：生成脱敏快照（share/create）与公开读取（share/view）
share_store.go     分享快照存储（shares.json，0600、7 天过期、上限 500 条）
web_grades.go      总分等第补齐（并发 + 缓存，顺带缓存各科等第）
web_growth.go      成长轨迹：单科等第轨迹汇总与缓存（growth）
web_exam_extra.go  等第换算、选项 / 得分区间分组
cred_crypto.go     凭据 AES-256-GCM 加解密
web_chat.go        WebChatSender：把原命令输出收集成 JSON 给前端
web/index.html     首页（总览 / 考试记录 / 成长轨迹 / 设置），原生 HTML/CSS/JS
web/exam.html      考试详情页（雷达图 / 科目 / 抽屉）
web/theme.css      共享样式
web/logo.svg       独立 Logo（SVG，可直接外链）
web/share-logo.png 微信等社交分享卡片缩略图（512×512，og:image）
web/favicon.*      站点图标
provider_qt.go     七天学堂接口适配
deploy/            脱敏后的 nginx / systemd / OAuth 配置示例
```

## 快速开始

```bash
# 1. 编译（部署机内存小的话，可在别的机器上交叉编译后传过去）
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o scorebot .

# 2. 准备运行目录（会话签名密钥 + 凭据加密密钥都放在这里，权限 600）
mkdir -p /opt/scorebot
cp scorebot /opt/scorebot/
head -c 32 /dev/urandom | base64 > /opt/scorebot/session.key
head -c 32 /dev/urandom | base64 > /opt/scorebot/cred.key
chmod 600 /opt/scorebot/session.key /opt/scorebot/cred.key

# 3. 写 OAuth 配置（示例见 deploy/oauth.env.example）
cp deploy/oauth.env.example /opt/scorebot/oauth.env
chmod 600 /opt/scorebot/oauth.env
$EDITOR /opt/scorebot/oauth.env

# 4. 安装服务（示例见 deploy/scorebot-web.service）
cp deploy/scorebot-web.service /etc/systemd/system/
systemctl daemon-reload && systemctl enable --now scorebot-web

# 5. 前端与反代（示例见 deploy/nginx.conf.example）
cp web/index.html web/exam.html web/theme.css web/favicon* <站点根目录>/
```

## 环境变量

| 变量 | 说明 | 默认值 |
| --- | --- | --- |
| `CHAT_ADAPTER` | 必须为 `web` | `cli` |
| `DATA_STORE` | 存储后端，推荐 `json` | `json` |
| `JSON_STORE_PATH` | JSON 存储文件路径 | `data.json` |
| `WEB_ADDR` | HTTP 监听地址 | `:8787` |
| `WEB_DIR` | 静态文件目录（留空则由 nginx 提供） | `web` |
| `SESSION_KEY_FILE` | 会话签名密钥文件 | `/opt/scorebot/session.key` |
| `CRED_KEY_FILE` | 凭据加密密钥文件（32 字节的 hex 或 base64） | 与 `JSON_STORE_PATH` 同目录的 `cred.key` |
| `CRED_KEY` | 凭据加密密钥（优先级高于密钥文件） | 空 |
| `OAUTH_CLIENT_ID` | OAuth 客户端 ID | 空（留空则关闭 OAuth 登录，仍可用访客模式） |
| `OAUTH_CLIENT_SECRET` | OAuth 客户端密钥 | 空 |
| `OAUTH_AUTH_URL` | 授权端点 | `https://id.example.com/oauth/authorize` |
| `OAUTH_TOKEN_URL` | Token 端点 | `https://id.example.com/oauth/token` |
| `OAUTH_USERINFO_URL` | 用户信息端点 | `https://id.example.com/oauth/userinfo` |
| `OAUTH_REDIRECT_URI` | 回调地址 | `https://grade.example.com/` |
| `OAUTH_SCOPE` | 授权范围 | `openid email profile` |
| `SHARES_FILE` | 分享快照存储文件 | 工作目录下的 `shares.json` |

> 部署到自己的域名时，请把上面示例端点全部替换成你的 OAuth 服务地址（或通过环境变量覆盖）。

## 接口

所有接口同时挂在 `/api/` 与 `/sbapi/` 两个前缀下（后者用于在 CDN 已缓存旧响应时绕开）。
访客模式下，浏览器直连七天学堂换取 token，并在每个请求上附带 `X-Guest-Token: <token>` 请求头（账号密码不经过本站服务器）。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `health` | 健康检查 |
| GET | `auth/me` | 当前登录状态（OAuth 会话或 `X-Guest-Token`；锁定态返回 `vault_locked:true` 与脱敏账号） |
| GET | `auth/login` | 跳转 OAuth 授权 |
| POST | `auth/callback` | 授权回调，换 token 并建立会话 |
| POST | `auth/logout` | 退出登录（同时清除服务器内存中的解锁凭据） |
| GET | `vault` | 零知识凭据库状态与各账号密文（供浏览器本机解密） |
| POST | `vault/unlock` | 提交浏览器本机解密后的凭据，只保存在服务器内存中 |
| POST | `vault/lock` | 立即锁定，清除内存中的解锁凭据 |
| POST | `vault/enable` | 把旧版（服务器密钥加密）账号迁移为零知识密文 |
| GET | `profile` | 当前绑定信息 + 已保存账号列表 |
| POST | `bind` / `unbind` / `switch` | 绑定（需附主密码加密的 `vault` 密文）/ 解绑 / 切换七天学堂账号（仅绑定账户） |
| GET | `exams` | 考试列表（含总分等第） |
| GET | `growth` | 成长轨迹：按科目返回历次考试等第（时间升序） |
| GET | `exam/detail?guid=` | 单场考试与科目明细 |
| GET | `exam/subject?guid=&km=` | 单科详情：答题卡、原卷、作文、分布 |
| POST | `share/create` | 生成考试报告分享链接（需登录；`hide_privacy` / `hide_cards` / `hide_rank`） |
| GET | `share/view?id=` | 公开读取分享快照（脱敏后的只读数据，无需登录） |
| GET | `unclaimed` | 未认领考试 |
| POST | `claim` | 认领考试 |
| POST | `command` | 原始命令通道（供调试） |

## 安全与隐私说明

- 浏览器访问本站静态资源与本站接口；绑定模式下七天学堂接口由本站服务端代为请求。访客模式的登录请求由浏览器直连七天学堂（`szone-my.7net.cc`，仅发送账号与编码后的密码），查询请求再以 token 交本站服务端转发，账号密码不经过本站服务器。
- 绑定模式启用零知识保护后，服务器磁盘只保存用主密码加密的密文（PBKDF2-SHA256 + AES-256-GCM），服务器拥有者无法从数据文件或备份还原账号密码；主密码仅存于浏览器页面内存，不发送、不落盘。需要说明的边界：查询成绩时浏览器会在本机解密并把凭据提交到服务器内存（不落盘，2 小时空闲或锁定 / 退出 / 重启即清除），服务端在运行期会短暂接触明文代用户请求七天学堂；忘记主密码无法找回，只能解绑后重新绑定。
- 未开启零知识保护的旧版绑定账号，凭据仍以服务器密钥（`cred.key`）AES-256-GCM 加密存放于服务器；设置页会提示迁移。
- 数据文件 `data.json`、密钥文件 `*.key`、`oauth.env`、分享快照 `shares.json` 已加入 `.gitignore`，请勿提交。
- 分享报告是生成时的脱敏快照：勾选隐藏的字段在服务端即被丢弃，快照不含凭据；默认 7 天后自动失效；快照存于 `shares.json`（0600，进程重启后仍有效）。
- 本项目仅供学习、研究使用，请遵守第三方平台服务条款并自行承担合规责任。

## 已知限制

- **科目明细**：七天网络的科目明细接口受会员权限限制，非会员账号只能拿到总分，前端会显示相应提示。这是平台侧限制，接口层无法绕过。
- 七天网络为单设备登录，网页端查询时若手机 APP 在线，可能出现互踢。
- 分享快照里的答题卡 / 原卷 / 作文图片是生成时刻的限时签名链接，过期后图片可能无法显示；总分、等第、分布等文字数据不受影响。

## 版权与致谢

- **原作者**：[Xuuyuan](https://github.com/Xuuyuan)
  - [ScoreBot-Go](https://github.com/Xuuyuan/ScoreBot-Go)：成绩查询机器人后端的原始实现（**MIT License**，`Copyright (c) 2026 Xuuyuan`）。本项目的登录、认领、查询流程与命令层代码衍生自该项目，原始版权声明保留在 [LICENSE](LICENSE) 中。
  - [MagicMirror](https://github.com/Xuuyuan/MagicMirror)：多阅卷平台的第三方客户端（**Apache License 2.0**）。本项目七天学堂的报告字段、答题卡卡面、作文统计、选项与得分区间分布等方案参考了该项目。
- **七天灵堂 Web 版**：新增的 Web 后端、访客模式、前端页面与文档，`Copyright (c) 2026 sibaihua`，以 MIT License 开源。
- 原始项目版权归原作者 **Xuuyuan** 所有；更完整的归属说明见 [NOTICE](NOTICE)。

---

# 原命令行版说明


**————散是满天星。如果现在不做些什么那我岂不是很亏？**

用 Go 编写的成绩查询机器人后端，默认运行方式为本地 CLI + JSON 文件存储。

> 注意：本项目会处理账号、密码、token、姓名、学校、学号、考试成绩和答题卡等敏感信息。公开部署、二次开发或提供服务前，请确认已经获得用户授权，并自行承担数据安全、合规和第三方平台服务条款风险。
> 本项目遵循 [MIT License](LICENSE) ，仅供学习、研究使用。您利用此代码（包括但不限于使用、复制、传播、分发等），即代表您已阅读、理解并同意：开发者无法预测您的行为，您必须负有因此而产生的包括但不限于法律责任的相关责任。

## 功能概览

- 好分数、七天网络、百分智平台的账号绑定及信息获取。
- 好分数、七天网络平台的成绩相关查询，包括：考试列表获取、考试详情获取、科目详情、答题详情获取、答题卡卡面图片获取、排名及均分数据获取（需要教师版账号）。
- 使用 QQ Bot 适配器和命令行 CLI Chat 适配器。
- 存储格式：MySQL、SQLite、JSON 和 内存。

## 项目架构

项目分为三层：

- 命令核心：`command_*.go`，解析命令、执行业务逻辑。
- Chat 适配器：对接不同聊天平台，负责消息的接收与发送。
- Store 适配器：对接不同存储后端，负责用户数据、缓存和消息去重。

默认运行方式：

```text
CLI 终端输入 -> MessageContext -> CommandHandler -> CLIChatSender + JSONStore
```

需要 QQ Bot 时，设置 `CHAT_ADAPTER=fc` 切换为：

```text
阿里云 FC / QQ Bot 事件 -> MessageContext -> CommandHandler -> QQChatSender + DataStore
```

## 运行及部署

### 环境要求

- Go 1.25.4 或兼容版本
- JSON / SQLite Store 无需外部依赖，开箱即用
- MySQL 8.x，仅使用 MySQL Store 时需要
- 阿里云函数计算 FC + `build-fc-zip.exe`，仅部署 QQ Bot 时需要

### 环境变量

#### Chat 入口

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `CHAT_ADAPTER` | 空 | 空值或任意非 `fc` 值走 CLI；设置为 `fc` 进入 FC + QQBot 模式 |
| `CLI_USER_ID` | `cli-user` | CLI 模式下的用户 ID |
| `CLI_USER_NAME` | `CLI User` | CLI 模式下的用户名 |
| `CLI_CONVERSATION_ID` | `cli` | CLI 模式下的会话 ID |

#### Store

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `DATA_STORE` | `json` | 可选 `json`、`sqlite`、`memory`、`mysql` |
| `JSON_STORE_PATH` | `data.json` | JSON Store 文件路径 |
| `SQLITE_STORE_PATH` | `data.sqlite` | SQLite Store 文件路径 |
| `DB_USER` | 无 | MySQL 用户名 |
| `DB_PASSWORD` | 无 | MySQL 密码 |
| `DB_HOST` | 无 | MySQL 主机 |
| `DB_PORT` | 无 | MySQL 端口 |
| `DB_NAME` | 无 | MySQL 数据库名 |

#### QQ Bot

| 变量 | 说明 |
| --- | --- |
| `qqbot_appId` | QQ Bot App ID |
| `qqbot_clientSecret` | QQ Bot Client Secret |

#### 远端通知

| 变量 | 说明 |
| --- | --- |
| `MOON_NOTIFY_ENDPOINT` | 通知接口地址 |
| `MOON_NOTIFY_BEARER_TOKEN` | Bearer Token |
| `MOON_NOTIFY_GROUP_ID` | 通知群 ID |

### 本地运行

直接启动即可进入 CLI 交互模式：

```powershell
go run .
```

```text
CLI chat started. Type /exit to quit.
> /帮助
> /绑定账号 1 账号 密码
> /查询
```

退出 CLI：

```text
/exit
```

#### Store 切换

默认使用 JSON 文件存储（`data.json`），可通过环境变量切换：

```powershell
# SQLite 存储
$env:DATA_STORE="sqlite"
go run .

# 纯内存存储（不落盘）
$env:DATA_STORE="memory"
go run .

# MySQL 存储
$env:DATA_STORE="mysql"
$env:DB_HOST="127.0.0.1"
$env:DB_PORT="3306"
$env:DB_USER="root"
$env:DB_PASSWORD="..."
$env:DB_NAME="qqbot"
go run .
```

#### 切换到 QQ Bot 模式

```powershell
$env:CHAT_ADAPTER="fc"
$env:qqbot_appId="..."
$env:qqbot_clientSecret="..."
go run .
```

#### 教师端分析（好分数）

查询 `/考试详情` 时，除了学生端的基本成绩，还可以展示教师端数据：年级/班级/联考排名、均分、最高分以及各科分析。这需要预先在 Store 中录入教师账号。

**步骤一**：首次启动 CLI 生成 `data.json`，退出后编辑：

```json
{
  "users": {},
  "teachers": {
    "测试一中": {
      "school": "测试一中",
      "account": "账号",
      "password": "密码",
      "tofenxi": ""
    }
  }
}
```

`school` 必须与学生绑定后好分数返回的学校名完全一致。

**步骤二**：启动并绑定学生账号，然后查询考试详情：

```text
> /绑定账号 1 账号 密码
 * 绑定成功！
用户基本信息：[测试一中]张三(20240001)

> /查询
[2024] 期中考试 ID: 1234567

> /考试详情 1234567
===== 考试概览 =====
总分 620 / 750

===== 考试数据 =====
- 总分 620 [联45|校15|班3]
参考人数 | 联 3200 校 800 班 45
平均分数 | 联 590 校 580 班 562
最高分数 | 联 735 校 720 班 685

===== 个人数据 =====
语文 105 [校30|班5]
数学 128 [校8|班1]
...
```

首次查询时系统检测到教师 cookie 为空，会用预置的账号密码自动登录教师端获取凭据，后续查询直接复用。若凭据过期也会自动重登刷新。

教师账号的 `tofenxi` 字段可选：

- 留空或不设置：通过教师平台获取数据（如上所示）
- 设为 `"TRUE"`：通过分析平台获取数据，需要账号有对应权限（例如： `校领导` 角色）
- 设为 `"FAILED"`：不使用该账号获取数据

#### 教师端分析（七天网络）

查询 `/考试详情` 时，除了学生端的基本成绩和等第，还可以展示教师端数据：联考/全校/班级的排名、考试人数、均分、最高分，以及赋分报告（物理/历史组排名）。这需要预先在 Store 中录入教师账号。

**步骤一**：编辑 `data.json`，在 `teachers` 中添加以 `QT-` 开头的条目：

```json
{
  "users": {},
  "teachers": {
    "QT-测试一中": {
      "school": "QT-测试一中",
      "account": "账号",
      "password": "密码",
      "login_mode": "web",
      "tofenxi": ""
    }
  }
}
```

`school` 字段必须带 `QT-` 前缀，名称使用规范化后的学校名（与代码内 `schoolMapping` 中的映射目标一致，例如 `测试一中` 而非 `测试县第一中学`）。

**步骤二**：启动并绑定七天网络学生账号，然后查询考试详情：

```text
> /绑定账号 4 账号 密码
 * 绑定成功！（七天）
用户基本信息：张三

> /查询
【七天网络考试列表】
[2024] 期中考试 ID: 123456

> /考试详情 123456
===== 考试概览 =====
总分 620 / 750
> 年级人数 800 | 等第 B3
> 预估年级排名 224-288

- 语文 105 [联320|校30|班3]
考试人数 | 联 3200 校 800 班 45
平均分数 | 联 106 校 104 班 102
最高分数 | 联 135 校 128 班 120

- 数学 128 [联80|校8|班1]
...

===== 物理/历史类排名 =====
- 总分 620 [县15|校3]
...
```

**登录模式**：系统默认使用 Web 模式登录教师端，若被顶号则自动回退到 APP 模式。登录成功后，根据学校名匹配租户列表，取学校名完全一致的租户进入。如需手动指定登录模式，则需要编辑 `data.json` 中对应教师条目的 `login_mode` 字段：

| 值 | 说明 |
| --- | --- |
| `"web"` 或不设置 | Web 端登录（默认），token 有效期较短、约 6 小时 |
| `"app"` | APP 端登录，token 有效期较长 |

**分析规则**：通过考试规则列表自动选择分析规则。若规则类型为"新高考赋分制"（RuleType=2），会额外查询物理组或历史组的排名报告。

**凭证管理**：登录成功后将 token、租户码、登录模式写入 Store，后续查询直接复用。若 token 过期或被顶号，系统自动重登刷新；若两次尝试后仍失败或凭据无效，则标记 `tofenxi` 为 `"FAILED"` 并推送给管理员，后续不再尝试。

> **注意**：七天网络教师端同一账号在同一时间、同一平台（Web/APP）内仅允许一台设备登录。使用相关功能时可能会将他人的正常登录状态踢下线。

### 本地部署（Windows / Linux）

项目默认即可本地运行，无需 MySQL 或云服务。

#### 构建

```powershell
# Windows（当前系统直接构建）
go build -trimpath -ldflags="-s -w" -o scorebot.exe .
```

在 Windows 上交叉编译 Linux 二进制：

```powershell
$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -trimpath -ldflags="-s -w" -o scorebot .; $env:GOOS=""; $env:GOARCH=""; $env:CGO_ENABLED=""
```

> **注意**：`$env:GOOS` 等环境变量会残留在当前 PowerShell 会话中。交叉编译后若需切回 Windows 构建，请执行 `$env:GOOS=''; $env:GOARCH=''; $env:CGO_ENABLED=''` 清除，或重新打开终端。

#### 运行

```bash
# 使用默认 JSON 存储
./scorebot

# 使用 SQLite 存储
DATA_STORE=sqlite ./scorebot

# 指定数据文件路径
JSON_STORE_PATH=/var/data/scorebot.json ./scorebot
```

#### 系统服务（Linux systemd）

```ini
[Unit]
Description=ScoreBot-Go CLI
After=network.target

[Service]
Type=simple
WorkingDirectory=/opt/scorebot
ExecStart=/opt/scorebot/scorebot
Environment="DATA_STORE=sqlite"
Environment="SQLITE_STORE_PATH=/opt/scorebot/data.sqlite"
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
```

#### 可行性说明

| 项目 | Windows | Linux |
| --- | --- | --- |
| CLI 交互模式 | 原生支持，pwsh / cmd / Windows Terminal | 原生支持，任何终端 |
| JSON Store | 单文件读写，无需外部依赖 | 同左 |
| SQLite Store | 纯 Go 驱动（modernc.org/sqlite），无 CGO | 同左，交叉编译无问题 |
| Memory Store | 进程内内存，无依赖 | 同左 |
| 编译产物 | 单 `.exe` 文件 | 单二进制文件 |

**局限：**
- 成绩查询需访问第三方平台 API（好分数、七天网络、百分智），需要互联网连接。
- QQ Bot 模式需要阿里云 FC 部署环境和已注册的 QQ Bot 应用。
- 无内置 HTTP API 或守护进程化，如有需要可配合 nginx/系统服务使用。

### FC 部署（QQ Bot）

阿里云函数计算 FC 的 Linux 构建命令：

```powershell
$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -trimpath -ldflags="-s -w" -o main .; $env:GOOS=""; $env:GOARCH=""; $env:CGO_ENABLED=""
& "$env:USERPROFILE\go\bin\build-fc-zip.exe" -output main.zip main
```

### 数据库迁移（仅 MySQL）

使用 MySQL Store 时，部署前先执行：

```text
migrations/20260505_runtime_schema.sql
```

JSON / SQLite Store 启动时会自动建表，无需手动迁移。

## 常用命令

```text
/绑定账号 [版本] [账号] [密码]
/取消绑定
/获取快照
/查询
/考试详情 [考试ID]
/答题卡 [科目ID-短号]
/科目详情 [科目ID-短号]
/错题详情 [科目ID-短号]
/答题详情 [科目ID-短号]
/帮助
```

## 基于本项目二次开发

### 扩展 Chat 适配器

实现 `ChatSender`：

```go
type ChatSender interface {
	SendText(ctx context.Context, msg *MessageContext, content string) map[string]any
	SendImage(ctx context.Context, msg *MessageContext, imageContent []byte, content string) map[string]any
	SendImageReader(ctx context.Context, msg *MessageContext, imageContent io.Reader, content string) map[string]any
}
```

然后在 `main.go` 或自己的入口中注入：

```go
handler := newCommandHandler(yourSender)
handler.handle(msgCtx)
```

现有实现：

- `QQChatSender`：QQ Bot 发送文本和图片。
- `CLIChatSender`：命令行输出文本，图片写入临时 PNG 文件并打印路径。

### 扩展 Store

实现 `DataStore` 接口：

```go
type DataStore interface {
    ViewUser(userKey string) map[string]any
    NewUser(userKey string)
    WriteUser(userKey string, data map[string]any)
    DeleteUser(userKey string)
    // ... 以及教师数据、缓存、消息去重等方法，见 data_store.go
}
```

然后在 `main.go` 的 `configureRuntimeFromEnv()` 中注册即可。

现有实现：

- `JSONStore`（默认）：单 JSON 文件持久化，零依赖，适合本地使用。
- `SQLiteStore`：SQLite 文件数据库，完整 SQL 支持，适合单机部署。
- `MySQLStore`：MySQL 数据库，适合 FC 云部署和多实例共享。
- `MemoryStore`：进程内内存，适合调试和演示，重启后数据丢失。

## 安全提示

- 不要提交真实 `.env`、数据库导出、用户数据、token 或部署密钥。
- 本项目会保存用户绑定信息（账号、密码与 token）：新绑定默认零知识加密（服务器只存主密码加密的密文），旧版数据为服务器密钥加密并在界面提示迁移；访客凭据只保存在用户本机浏览器，服务端仅内存保留短期 token。
- 第三方平台接口可能受平台规则、风控策略和服务条款限制，请自行确认使用边界。
