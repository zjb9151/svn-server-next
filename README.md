# SVN Server Next

> 一体化 Subversion 服务管理平台 —— 内置美观 Web 控制台，统一管理仓库、账号、权限、钩子、备份、证书与双协议（`svn://` 与 `http(s)://`），参考 VisualSVN / 1Panel / FnSVN 的能力模型打造。

[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Vue](https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vue.js&logoColor=white)](https://vuejs.org/)
[![Element Plus](https://img.shields.io/badge/Element%20Plus-2.8-409EFF)](https://element-plus.org/)
[![License](https://img.shields.io/badge/License-MIT-green)](LICENSE)

---

## 目录

- [项目简介](#项目简介)
- [核心特性一览](#核心特性一览)
- [界面预览](#界面预览)
- [功能详解](#功能详解)
  - [1. 工作台概览 Dashboard](#1-工作台概览-dashboard)
  - [2. 仓库全生命周期管理](#2-仓库全生命周期管理)
  - [3. 仓库在线浏览与提交分析](#3-仓库在线浏览与提交分析)
  - [4. 细粒度目录访问权限（authz）](#4-细粒度目录访问权限authz)
  - [5. SVN 账户、用户组与 Web 管理员](#5-svn-账户用户组与-web-管理员)
  - [6. 9 类原生钩子可视化与执行器](#6-9-类原生钩子可视化与执行器)
  - [7. 自动化备份与恢复](#7-自动化备份与恢复)
  - [8. SSL/TLS 证书与 ACME 自动续期](#8-ssltls-证书与-acme-自动续期)
  - [9. 审计日志与系统告警中心](#9-审计日志与系统告警中心)
  - [10. 协议服务与在线组件管理](#10-协议服务与在线组件管理)
  - [11. 系统设置与开机自启](#11-系统设置与开机自启)
- [系统架构与技术栈](#系统架构与技术栈)
- [快速开始](#快速开始)
  - [运行环境](#运行环境)
  - [Windows 部署](#windows-部署)
  - [Linux 部署](#linux-部署)
  - [Docker / 二进制打包](#docker--二进制打包)
- [从源码编译](#从源码编译)
- [命令行子命令](#命令行子命令)
- [配置文件说明](#配置文件说明)
- [目录结构](#目录结构)
- [安全与设计约束](#安全与设计约束)
- [常见问题 FAQ](#常见问题-faq)
- [License](#license)

---

## 项目简介

**SVN Server Next** 是面向企业内部的一站式 Subversion（SVN）服务管理平台。它不重新实现 SVN 协议内核，而是封装并调度官方原生组件（`svnadmin`、`svnlook`、`svn`、`svnserve`、Apache `httpd` + `mod_dav_svn` + `authz_svn`），通过统一、现代、可视化的 Web 控制台完成 SVN 服务的全生命周期运维。

平台采用 **Go 单二进制 + 内嵌 Vue 3 前端** 的形态：编译产物只有一个可执行文件，前端静态资源通过 `embed.FS` 打入二进制，不需要额外部署 Nginx 或 Node 运行时；元数据默认使用内嵌 SQLite（同时支持 MySQL / PostgreSQL），配置通过 `config.yaml` 持久化管理。

### 设计亮点

| 能力 | 说明 |
| --- | --- |
| 🧩 **一体化单二进制** | 后端 API + Web UI + 钩子执行器（Hook Runner）+ 定时任务调度全部集成在一个二进制内 |
| 🔁 **双协议统一** | `svn://`（svnserve）与 `http(s)://`（Apache mod_dav_svn）共用同一套账号、权限、钩子策略 |
| 📦 **组件在线管理** | 不强制内置 Subversion / Apache，可指定本机路径，也可在线下载安装、升级、卸载；Windows 与 Linux 全平台可用 |
| 🗂️ **原生仓库兼容** | 所有仓库操作基于官方 `svnadmin` / `svnlook` 命令，不修改仓库内部格式，可脱离平台用原生 SVN 工具访问 |
| 🛡️ **密钥安全隔离** | 通知 Webhook、镜像凭证等敏感信息加密存放在独立 secret 目录，仅在钩子执行时以环境变量注入 |
| 📊 **可视化丰富** | 文件在线高亮预览、提交日志与 diff、提交热力图（ECharts）、文件锁管理、流量统计、告警中心 |

---

## 核心特性一览

- **仓库管理**：新建（支持标准 `trunk/branches/tags` 结构）、删除/仅移除管理、重命名、启用/禁用、记录描述、仓库大小/最新版本/UUID/存储路径、扫描并导入已有仓库（支持"复制到当前仓储目录"或"保留原目录"）、每仓库独立协议开关
- **仓库在线浏览**：目录树与版本切换、文件高亮查看（highlight.js）、二进制/超大文件提示、文件下载、提交日志（作者/时间/备注/路径筛选、变更文件列表与 diff）、提交热力图（按时间、作者分布、小时/星期图表，ECharts）、文件锁（查询/加锁/解锁/强制解锁）
- **权限管理**：兼容原生 `authz` 语义的可视化配置，支持根目录权限与子目录细粒度授权，支持用户、用户组、`*`（所有已认证账户）三类主体，读 / 读写 / 无权限，实时展示"目前生效权限"
- **账号体系**：SVN 客户端账户（与 Web 管理员完全独立）、用户组、Web 管理员（管理员/只读两种角色）、最后登录时间、密码修改时间、自助修改密码、按仓库批量授权
- **钩子体系**：覆盖全部 9 类原生钩子（Commit / Lock / Revprop 三组）；内置 Hook Runner 统一执行，支持多解释器（bash / sh / python / powershell）、超时控制、输出捕获、执行日志、脚本版本历史与一键回滚、试运行（Dry-run）、内置模板库、密钥环境变量注入
- **备份与恢复**：单仓库可单独设置备份路径后进行全量/增量手动备份（`svnadmin dump` → gzip）、可维护多个本地或 SMB / FTP / FTPS / SFTP / WebDAV 备份路径并指定默认路径、Cron 定时任务（可视化设置并预览执行时间，全量备份按保留份数自动清理）、下载备份、从备份恢复到仓库（增量恢复会自动装载备份链）、全局备份记录浏览
- **证书管理**：上传自有证书（自动解析域名/颁发者/有效期）、ACME 自动申请（Let's Encrypt / ZeroSSL / 自定义 CA）、HTTP-01 与 DNS-01（阿里云、腾讯云、Cloudflare 等 DNS 账户）、到期自动续签、自动续签开关、绑定/解绑 HTTPS、过期提醒
- **审计与告警**：登录、账号、分组、权限、仓库、锁、钩子、备份、证书、系统，以及 SVN 客户端检出/更新/提交等全分类审计日志，支持时间/操作人/分类/关键字查询；系统告警中心（未读/已读、未处理/已处理、批量操作、告警详情、Webhook 推送）
- **系统运维**：协议开关与端口配置、Apache 托管/外部两种运行模式、服务启停/重启、开机自启、实时服务状态与端口监听监控、运行组件在线安装/更新/卸载、系统日志查看与轮转策略

---

## 界面预览

### 工作台概览

![工作台概览](docs/images/01-dashboard.png)

### 仓库管理与仓库详情

![仓库管理](docs/images/02-repos.png)

![仓库文件浏览](docs/images/03-repo-browse.png)

![提交日志](docs/images/04-repo-log.png)

![提交热力图](docs/images/05-repo-stats.png)

![访问权限](docs/images/06-repo-perms.png)

![仓库钩子](docs/images/07-repo-hooks.png)

### 账号、钩子、备份、证书

![SVN 账户](docs/images/08-accounts.png)

![全局钩子中心](docs/images/09-hooks.png)

![钩子模板库](docs/images/10-hooks-templates.png)

![仓库备份](docs/images/11-backups.png)

![证书管理](docs/images/12-certs.png)

### 审计、设置与告警中心

![审计日志](docs/images/13-audit.png)

![系统设置 - 协议与服务](docs/images/14-settings-proto.png)

![系统设置 - 运行组件](docs/images/15-settings-components.png)

![系统设置 - 服务状态](docs/images/17-settings-status.png)

![告警中心](docs/images/16-alert-center.png)

---

## 功能详解

### 1. 工作台概览 Dashboard

概览页是管理员进入系统的第一视图，集中呈现运行态势：

- **核心指标卡片**：仓库数量、总仓库大小、SVN 账号数、分组数、近 7 天成功备份、近 7 天钩子失败、未处理告警、近 3 个月上行/下行流量，以及当前上行/下行实时网速（约每秒刷新）
- **服务状态**：svnserve 与 Apache 的启用状态、运行状态、监听端口、PID、版本/运行模式、最近错误；支持在工作台直接 **启动 / 停止 / 重启**；组件有新版本时会出现升级提示并可一键跳转
- **侧栏就绪状态**：左下角同时显示 SVN 服务与 HTTP 服务是否已就绪，以及对应监听端口（启用 HTTPS 时一并显示 HTTPS 端口）
- **未处理告警**：内置告警列表（来源、级别、内容、时间），支持内联 **已读**、**已处理**，以及"查看全部 →"跳转告警中心抽屉
- **最近操作**：最近管理端审计事件，以及 SVN 客户端的检出、更新、提交（时间、操作人、动作、仓库/版本）

---

### 2. 仓库全生命周期管理

**仓库列表页**（`仓库管理`）：

- 顶部统计：托管仓库数、SVN 账户数、当前已启用的连接协议（`svn://` 地址、`http(s)://` 地址）
- 仓库存储根目录与 SVN 端口展示，提供"修改存储目录 →"快捷入口
- 每个仓库卡片展示：启用状态、占用空间、最新版本（或异常提示）、仓库描述、各协议访问 URL（带一键复制）、快捷操作（浏览仓库 / 访问权限 / 改名 / 删除）
- 支持按仓库名称搜索

**新建仓库**：

- 指定名称（字母/数字/`_ . -`）、描述
- 可选启用"标准结构"：自动创建 `trunk`、`branches`、`tags`
- 自动写入 9 类钩子入口脚本，配置默认权限策略

**导入已有仓库（扫描已有仓库）**：

- 指定扫描目录（默认使用当前仓库存储目录）
- 对扫描到的每个仓库可选择导入方式：
  - **复制到当前仓储目录**：按现有逻辑复制仓库数据到平台统一目录
  - **维持原有仓储目录**：仅纳入平台管理，不复制仓库（以 `external` 标记），平台通过内部 serve-root 桥接对外提供服务，**不会**在仓库目录中创建任何链接，避免误删风险
- 导入后自动刷新钩子入口、纳入权限与备份体系

**删除仓库**：

- 必须输入仓库名称确认
- 可选择 **是否永久删除**：
  - 不勾选：仅移除平台管理（账号权限、钩子、备份任务等），仓库数据目录保留
  - 勾选：移除管理并彻底删除仓库数据目录
- 可选择同时删除该仓库的全部备份

**仓库详情页**（`/repos/:id`）：

- 顶部展示 UUID、存储路径（带复制按钮）、协议访问地址列表（`svn://`、`http://`、`https://`）
- 提供：启用/停用开关、仓库详情（描述、启用状态、允许 `svn://`、允许 `http(s)`、允许修改提交日志）、改名、删除仓库、进入"提交规则与通知"
- Tab 页：文件浏览 / 提交日志 / 提交热力图 / 文件锁 / 访问权限 / 钩子 / 备份（选择备份路径后可全量/增量备份，下载、恢复或删除备份）

![仓库备份](docs/images/18-repo-backup.png)

![仓库钩子详情](docs/images/19-repo-hooks-detail.png)

---

### 3. 仓库在线浏览与提交分析

**文件浏览**：

- 面包屑路径导航 + 版本选择器（`HEAD` 或指定版本号）
- 文件夹优先排序，展示名称、大小、版本、作者、修改时间
- 被锁定的文件显示锁图标与锁定者提示
- 点击文件打开抽屉：文本/代码自动语法高亮（highlight.js），支持下载；超过 1MB 或二进制文件提示下载查看

**提交日志**：

- 按作者、开始/结束日期、备注/路径关键字筛选，可选最近 50/100/200/500 条
- 点击某条记录打开变更详情抽屉：提交人、时间、完整备注、变更文件列表（`A/M/D/R` 标记、复制来源）、彩色 diff（内容过大自动截断提示）

**提交热力图**：

- 时间范围：近 3 个月 / 半年 / 一年 / 三年 / 全部
- 提交人筛选
- 年度热力图（按天着色）+ 三张 ECharts 图表：提交作者分布、按小时分布、按星期分布

**文件锁管理**：

- 列出仓库当前全部锁（路径、锁定者、锁定时间、过期时间、备注）
- 支持单个/批量 **解锁** 与 **强制解锁**
- 支持在页面中为指定路径 **加锁**（指定锁定者与备注）
- 锁定与解锁操作全部记录到审计日志（`lock` 分类）

---

### 4. 细粒度目录访问权限（authz）

兼容原生 `authz` 语法的可视化权限配置，`svn://` 与 `http(s)://` 共用同一套规则：

- **仓库根目录权限**：按账户或用户组授予根目录的 `只读` / `读写` / `无权限`
- **子目录授权**：为以 `/` 开头的任意仓库路径设置独立权限（如 `/trunk/docs`），未单独设置的目录继承上级权限
- **目前生效的权限**：实时汇总当前已保存配置中拥有读/读写权限的账户、所属用户组、根目录权限（以及生效来源，如直接授权或通过用户组授权）
- 保存后自动刷新 `passwd` / `authz-svn` / `authz-http` / `htpasswd` 等原生配置文件，无需手动干预
- 未授权账户与匿名访问默认被拒绝

---

### 5. SVN 账户、用户组与 Web 管理员

- **SVN 客户端账户**（用于 SVN 客户端检出、更新、提交，与 Web 管理员相互独立）：
  - 用户名、密码（至少 8 位）、姓名、邮箱、用户组、启用/停用、备注
  - 展示 **最后登录时间** 与 **密码修改时间**
  - bcrypt 哈希写入 `htpasswd`（Apache 认证），AES-GCM 加密明文写入 `passwd`（svnserve 认证），一套账号同时适配两套协议
  - 支持按用户名/姓名/邮箱搜索
- **用户组**：全局共享，将多个 SVN 账户归入同一用户组，便于跨仓库统一授权
- **按仓库批量授权**：从账户页直接进入，为选定仓库批量授予账户/用户组权限
- **Web 管理员**：登录管理平台的账户，支持 **管理员** 与 **只读（viewer）** 两种角色，只读角色仅可查看；记录最后登录时间与 IP
- **自助修改密码**：SVN 账户可通过 `/self-password` 页面自助修改密码（无需 Web 管理员权限）

---

### 6. 9 类原生钩子可视化与执行器

平台内置 **Hook Runner** 执行器，是全部 9 类 SVN 原生钩子的统一入口：

| 分组 | 钩子 | 触发时机 | 类型 |
| --- | --- | --- | --- |
| Commit | `start-commit` | 提交开始前触发 | 阻断 |
| Commit | `pre-commit` | 事务提交前触发，stderr 返回客户端 | 阻断 |
| Commit | `post-commit` | 提交成功后执行，失败不影响提交 | 通知/审计 |
| Locks | `pre-lock` | 文件加锁前校验阻断 | 阻断 |
| Locks | `post-lock` | 加锁成功后执行 | 通知/审计 |
| Locks | `pre-unlock` | 解锁前校验阻断 | 阻断 |
| Locks | `post-unlock` | 解锁成功后执行 | 通知/审计 |
| Revprop | `pre-revprop-change` | 修改版本属性前校验阻断（默认拒绝改日志） | 阻断 |
| Revprop | `post-revprop-change` | 版本属性修改完成后审计通知 | 通知/审计 |

**仓库级钩子配置**：

- 每个钩子独立启用/禁用、选择解释器（bash / sh / python / powershell）、编辑脚本、设置超时时间、绑定所需密钥
- 在线代码编辑器（CodeMirror）支持语法高亮
- 每次保存生成版本快照，支持历史查看与一键 **回滚** 到任意历史版本
- **试运行（Dry-run）**：在页面直接模拟参数执行当前脚本，预览 stdout / stderr / 退出码，不影响真实仓库
- 环境变量统一注入：`SVN_REPO_NAME`、`SVN_REPO_PATH`、`SVN_USER`、`SVN_HOOK_TYPE`、`SVN_TXN`/`SVN_REV`、`SVN_BIN_DIR`、`SVN_ARG_*` 等
- 捕获 stdout/stderr、退出码、耗时、是否超时，全部持久化到执行日志

**全局钩子中心**（`钩子中心`）：

- **执行日志**：按仓库、钩子类型、结果、执行类型（真实/试运行）筛选，分页查看；点击行查看完整参数、stdin、stdout、stderr、退出码、耗时
- **模板库**：平台级内置模板，所有仓库可引用；内置模板包括：提交信息校验、禁止大文件、敏感词拦截、Tag 冻结、企业微信/钉钉/飞书通知、Webhook 推送、镜像同步、锁变更通知、仅允许锁拥有者解锁等；支持自定义模板
- **密钥**：集中维护通知 Webhook 地址、镜像凭证等敏感信息；加密存放在独立 secret 目录，页面不回显明文；脚本中通过环境变量 `SECRET_<名称>` 读取
- **钩子设置**：默认超时、输出捕获上限、新仓库是否允许修改提交日志、告警 Webhook 地址

---

### 7. 自动化备份与恢复

- **备份设置**：仓库详情「备份」页可设置该仓库的备份路径、备份方式（全量备份/增量备份）、保留份数和定时备份开关。备份路径默认填充系统默认路径。手动备份和定时备份都使用这些设置。全量备份需设置保留份数；增量备份时保留份数不可编辑且留空，历史备份全部保留以便按链恢复。定时备份开关单独一行，打开后显示 Cron 输入框，点击可打开可视化设置弹框，按秒/分/时/天/月/周/年勾选并预览最近 5 次执行时间；关闭开关后隐藏 Cron。保存设置按钮单独一行，保存后显示下次执行时间与上次执行时间。定时任务按备份方式执行；增量定时任务在缺少基础备份时会先做全量备份，没有新提交时跳过。若仓库所选备份路径被删除，该仓库备份会失败并停止，需重新选择路径后才能继续
- **手动备份**：备份页可立即全量备份或立即增量备份。全量备份调用 `svnadmin dump --deltas`，生成 `<repo>-r<rev>-<time>.dump.gz`；增量备份调用 `svnadmin dump --incremental --deltas -r <base+1>:<head>`，生成 `<repo>-incr-r<base>-r<head>-<time>.dump.gz`。增量备份需要先有一份成功的全量备份，且仓库必须有新提交
- **切换备份方式**：保存时若备份方式发生变化，会弹出确认框。切到全量备份时可选择“删除历史增量备份并重新开始全量备份”或“保留历史增量备份并重新开始全量备份”；切到增量备份时可选择“删除历史全量备份并重新开始增量备份”或“保留历史全量备份并重新开始增量备份”。只有选择删除时才会清理对应历史备份
- **保留策略**：全量备份超过保留份数的历史备份自动清理；仍被较新增量备份依赖的全量/增量文件会继续保留。增量备份方式不按保留份数清理
- **备份路径**：「仓库备份」页可添加多个备份存储位置，并指定其中一个为默认路径。默认路径不允许删除。支持本地目录与 UNC，以及 SMB、FTP、FTPS、SFTP、WebDAV 远程路径；可测试连接，保存后立即用于后续备份。远程密码加密保存。已有备份仍按记录中的原路径访问，切换路径不会自动迁移历史文件。删除非默认路径后，使用该路径的仓库备份会失败并停止
- **备份记录**：全局列表展示仓库、触发方式（手动/定时）、类型（全量/增量）、文件名、大小、版本、状态（成功/失败）、操作人、开始/结束时间，支持按仓库筛选
- **下载与恢复**：在仓库详情「备份」页或「仓库备份」页下载备份包、从成功的备份恢复仓库、或删除备份记录。恢复增量备份时会按链装载对应全量备份及后续增量备份；删除仍被增量备份依赖的文件会被拒绝
- **并发保护**：同一仓库的备份/恢复/改名/删除操作互斥，避免并发损坏
- **备份失败自动告警**：写入告警中心并可推送 Webhook

---

### 8. SSL/TLS 证书与 ACME 自动续期

- **证书列表**：展示域名、其他 SAN 域名、申请方式（上传 / ACME）、ACME 账户、状态（有效 / 即将过期 / 已过期 / 签发中 / 错误）、颁发机构、自动续签开关、过期时间、备注
- **上传证书**：粘贴或上传证书链与私钥，自动解析域名、颁发者、有效期；支持编辑名称与自动续签（ACME）
- **申请证书（ACME）**：
  - 支持多域名（主域名 + SAN）
  - **ACME 账户管理**：Let's Encrypt、ZeroSSL、自定义 CA Directory URL，密钥算法可选
  - **DNS 账户管理**：支持阿里云、腾讯云、Cloudflare 等 DNS 服务商，用于 DNS-01 验证（内网/泛域名场景）
  - 申请过程日志可查看，失败原因透传
- **自动续签**：定时任务检查到期时间（默认提前 30 天续签、提前 15 天告警），自动续签并重载 Apache
- **HTTPS 绑定**：一键绑定/解绑 HTTPS 站点；支持下载证书；删除时可选吊销
- **HTTPS 配置**：在系统设置中可配置支持的 TLS 协议版本（TLS 1.0~1.3）、加密套件、HTTPS 端口、HTTP 强制跳转 HTTPS

---

### 9. 审计日志与系统告警中心

**审计日志**：

- 全平台操作留痕，分类覆盖：登录（auth）、管理员、账号、分组、权限、仓库、锁、钩子、备份、证书、系统，以及 SVN 客户端检出、更新、提交
- 支持按时间范围、操作人、分类、关键字查询，分页展示
- 记录时间、操作人（及类型）、分类、动作、对象、详情、IP、成功/失败
- 可配置保留天数，超期自动清理

**系统告警中心**：

- **入口**：顶栏通知铃铛（未处理数量徽标 / 未读提示点）+ 工作台"未处理告警"卡片 + 系统设置服务状态页
- **统计图块**：未处理 / 未读 / 已处理 / 全部，点击快速切换
- **多维筛选**：状态（未处理 / 未读 / 已读 / 已处理 / 全部）、来源（svnserve、Apache、Subversion、证书、备份、仓库）、级别（错误 / 警告）、关键字搜索
- **操作能力**：
  - 单条：查看详情、标记已读、标记已处理
  - 批量：全部标记已读、全部标记已处理
  - 告警详情弹窗：级别、来源、状态、发生时间、已读时间、处理时间、处理人、完整内容
- **状态流转**：`is_read` / `read_at`、`resolved` / `resolved_at` / `resolved_by`，服务恢复后系统自动将对应来源的告警标记为已处理
- **Webhook 推送**：告警事件可配置 Webhook URL 以 JSON POST 推送

---

### 10. 协议服务与在线组件管理

**协议与服务**：

- **全局设置**：
  - **监听地址**：所有协议服务共用的绑定地址——`0.0.0.0` 监听全部网卡（默认），`127.0.0.1` 仅本机访问，也可填本机某块网卡 IP 只在该网卡提供服务；`svnserve` 以 `--listen-host` 接收，Apache 则以 `Listen <地址>:<端口>` 与 `<VirtualHost <地址>:<端口>>` 生成，因此对 `svn://` 与 `http(s)://` **同时生效**
  - **站点域名**：`svn://` 与 `http(s)://` 共用，同时用于 Apache `ServerName`、检出 URL 和 SVN 认证 Realm
  - **访问路径前缀**：默认 `/svn`，`svn://` 与 `http(s)://` 共用。例如前缀为 `/svn` 时，检出地址为 `svn://host/svn/<仓库名>` 与 `http(s)://host[:port]/svn/<仓库名>`
  - **仓库存储目录**：所有 SVN 仓库数据的根目录，修改后需重启生效
- **`svn://`（svnserve）**：独立开关、端口（默认 3690）
- **`http(s)://`（Apache mod_dav_svn）**：
  - HTTP 开关、端口（默认 80）、HTTPS 开关与端口（默认 443）
  - SSL 证书选择、TLS 协议版本、加密套件
  - HTTP 强制跳转 HTTPS
  - **Apache 运行模式**：
    - `托管（managed）`：由本程序启动独立 httpd 进程，自动生成完整配置
    - `外部（external）`：生成 include 配置文件并调用用户指定的重载命令（适合已部署系统 Apache 的环境）
- **备份路径**：在「仓库备份」页设置，支持多个本地或远程位置，并指定默认路径，保存后立即生效
- 保存配置后自动生成对应原生配置文件并重载服务，失败自动回滚

**在线组件管理**（系统设置 → 运行组件）：

- 本程序不强制内置 Subversion 与 Apache：
  - 可填写本机已安装的组件路径（Subversion 为包含 `svnadmin/svnserve/svnlook` 的目录；Apache 为包含 `bin`、`modules` 的安装根目录），也可直接粘贴可执行文件路径自动识别目录
  - 也可点击 **在线安装**，自动从官方/镜像源下载并安装到指定目录（Linux 下独立安装，不写 `/usr`、`/etc`，无需 root 权限）
- **版本检测与在线更新**：定时检测最新版本；发现新版可一键在线升级
- **卸载**：删除已安装的程序文件（仓库数据与配置保留）
- **支持镜像加速**：`components.download_mirror` 可配置下载代理前缀
- 任务进度条与详细状态实时反馈

---

### 11. 系统设置与开机自启

系统设置包含 5 个标签页：

1. **协议与服务**：全局设置（监听地址、站点域名、访问路径前缀、仓库存储目录）、svnserve / Apache 协议开关与端口、HTTPS 配置、Apache 运行模式
2. **运行组件**：Subversion / Apache 路径配置、在线安装/更新/卸载、版本检测
3. **日志与会话**：日志等级、单文件大小、保留文件数、保留天数、审计日志保留天数、钩子日志保留天数、默认备份保留份数、会话超时（分钟）；只读配置信息展示（配置文件路径、监听地址、数据目录、数据库、运行身份等）
4. **服务状态**：服务与端口监听状态实时展示、开机自启开关、"重新生成配置并重载服务"按钮、告警列表与详情
5. **系统日志**：查看运行日志并按级别筛选

**开机自启**：

- 支持 Windows（注册表 Run / 服务方式）与 Linux（systemd）
- 通过 Web 页面开关一键设置，配置写入 `server.autostart`

---

## 系统架构与技术栈

```
┌──────────────────────────────────────────────────────────────────────┐
│                  Web 管理控制台（Vue 3 + Element Plus）               │
│   概览 / 仓库 / 账户 / 备份 / 钩子 / 证书 / 审计 / 系统设置 / 告警中心   │
└──────────────────────────────┬───────────────────────────────────────┘
                               │ REST API (JSON)
┌──────────────────────────────▼───────────────────────────────────────┐
│                    Go 后端服务（单二进制 · Gin）                       │
│  ┌────────────┬────────────┬────────────┬────────────┬────────────┐  │
│  │ API 层      │ Core 核心  │ Service    │ Components │ Scheduler  │  │
│  │ 鉴权/校验    │ 仓库/权限  │ svnserve   │ 在线下载   │ 备份/续签  │  │
│  │ 审计/返回    │ 账号/钩子  │ Apache 管控│ 安装/更新  │ 日志清理   │  │
│  │            │ 备份/告警  │ 端口监控   │ 版本检测   │ 登录日志   │  │
│  └────────────┴────────────┴────────────┴────────────┴────────────┘  │
│        │ 元数据（GORM）        │ 原生配置生成         │ Hook Runner    │
│  ┌─────▼──────────────┐ ┌─────▼──────────────┐ ┌─────▼──────────────┐ │
│  │ SQLite / MySQL /   │ │ passwd / authz     │ │ svn-server-next    │ │
│  │ PostgreSQL         │ │ htpasswd / httpd   │ │ hook-runner        │ │
│  └────────────────────┘ └────────────────────┘ └────────────────────┘ │
└──────────────────────────────┬───────────────────────────────────────┘
                               │ 调用官方组件
┌──────────────────────────────▼───────────────────────────────────────┐
│    Subversion 官方工具链（svnadmin / svnlook / svn / svnserve / svnsync）│
│    Apache httpd + mod_dav_svn + mod_authz_svn + mod_ssl（HTTP/HTTPS）  │
└──────────────────────────────────────────────────────────────────────┘
```

### 技术栈

| 层次 | 技术 |
| --- | --- |
| 后端语言 | Go 1.27 |
| HTTP 框架 | Gin |
| ORM | GORM（SQLite / MySQL / PostgreSQL） |
| 前端框架 | Vue 3 + Vue Router + Element Plus |
| 图表 | ECharts |
| 代码编辑/高亮 | CodeMirror 6、highlight.js |
| ACME 证书 | go-acme/lego/v4 |
| 定时任务 | robfig/cron/v3 |
| 日志 | log/slog + lumberjack 轮转 |
| 前端构建 | Vite 5 |
| 嵌入式前端 | `embed.FS` |

---

## 快速开始

### 运行环境

- **操作系统**：Windows 10/11、Windows Server 2016+、Linux（amd64 / arm64）
- **浏览器**：Chrome / Edge / Firefox / Safari 现代浏览器
- **依赖组件**（二选一）：
  - 系统已安装 Subversion 与 Apache（含 `mod_dav_svn`、`mod_authz_svn`）
  - 或通过控制台"运行组件"页面 **在线安装**
- **默认端口**：Web 控制台 `8080`、SVN `3690`、HTTP `80`、HTTPS `443`（均可配置）

### Windows 部署

1. 下载 `svn-server-next-windows-amd64.exe`，放到任意目录（如 `D:\svn-server-next\`）
2. 双击运行，或在终端中执行：

```powershell
.\svn-server-next.exe
```

3. 首次启动会自动生成 `config.yaml` 与 `data/` 目录，并在控制台输出初始管理员 `admin` 的随机密码（**请立即登录修改**）：

```
==== 初始管理员 admin 密码: Svn@xxxxxxxxxxxx ====
Web 管理界面监听 addr=:8080
```

4. 浏览器访问 `http://127.0.0.1:8080`，使用 `admin` 与初始密码登录
5. 进入 **系统设置 → 运行组件**：
   - 若未检测到 Subversion / Apache，点击「在线安装」一键安装
   - 或手动填写本机已安装的路径后保存
6. 进入 **系统设置 → 协议与服务**，按需开启 `svn://` 与 `http(s)://` 并保存

### Linux 部署

```bash
# 1. 下载二进制
chmod +x svn-server-next-linux-amd64
mkdir -p /opt/svn-server && mv svn-server-next-linux-amd64 /opt/svn-server/svn-server-next

# 2. 启动（默认读取同目录 config.yaml）
cd /opt/svn-server
./svn-server-next

# 3. 访问 Web 控制台
#    http://<服务器IP>:8080
```

- Linux 上在线安装组件会独立解包到配置的目录（默认 `data/runtime/<组件>`），**不写入 `/usr`、`/etc`，也不需要 root 权限**
- 如需 `svnserve` 监听 3690、Apache 监听 80/443 等特权端口，请以 root 运行或通过防火墙/端口转发处理
- 如需指定运行身份，在 `config.yaml` 的 `runtime.run_user` / `runtime.run_group` 中配置

### Docker / 二进制打包

仓库提供 Linux Docker 打包脚本（`scripts/pack-linux-docker.ps1` / `scripts/pack-linux-docker.sh`），用于将编译产物与运行所需文件整理为可部署包；详细部署说明另见 `release/DEPLOY.md`。

---

## 从源码编译

### 依赖

- Go 1.27+
- Node.js 18+（仅构建前端时需要）

### 构建脚本

**Windows（PowerShell）**：

```powershell
# 构建本机 Windows amd64
.\scripts\build.ps1

# 指定版本
.\scripts\build.ps1 -Version 1.2.0

# 交叉编译 Linux amd64
.\scripts\build.ps1 -GOOS linux -GOARCH amd64 -Version 1.2.0

# 交叉编译 Linux arm64
.\scripts\build.ps1 -GOOS linux -GOARCH arm64 -Version 1.2.0
```

**Linux / macOS（bash）**：

```bash
# 构建 Linux amd64
GOOS=linux GOARCH=amd64 VERSION=1.2.0 scripts/build.sh

# 其他平台
GOOS=windows GOARCH=amd64 VERSION=1.2.0 scripts/build.sh
```

脚本会先构建前端（`web/dist`）再编译二进制，产物位于 `dist/svn-server-next-<platform>`。

### 手动构建

```bash
# 1. 前端
cd web
npm ci
npm run build
cd ..

# 2. 后端（前端会通过 embed.FS 打入二进制）
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=1.2.0" -o dist/svn-server-next ./cmd/svn-server-next
```

### 运行测试与静态检查

```bash
go test ./...
go vet ./...
```

---

## 命令行子命令

| 命令 | 说明 |
| --- | --- |
| `svn-server-next [--config path]` | 启动 Web 控制台与 SVN 服务（默认读取可执行文件同目录的 `config.yaml`） |
| `svn-server-next hook-runner --config path <hook-type> <REPOS> [args...]` | 钩子执行器，由仓库 `hooks/` 下的入口脚本自动调用，无需手动执行 |
| `svn-server-next reset-admin [--config path] [--user admin] [--password xxx]` | 重置/创建 Web 管理员密码（不指定密码则随机生成并输出） |
| `svn-server-next version` | 输出当前版本号 |

---

## 配置文件说明

配置文件默认位于可执行文件同目录的 `config.yaml`，Web 页面保存设置时会自动重写。首次启动若无该文件会自动生成默认配置。

```yaml
server:
  listen: ":8080"                    # Web 监听地址
  session_timeout_minutes: 120       # 会话超时（分钟）
  autostart: false                   # 开机自启
  init_admin_password: ""            # 首次初始化管理员的密码，留空则随机生成并打印

log:
  level: info                        # debug | info | warn | error
  file: ""                           # 日志文件路径
  max_size_mb: 50                    # 单文件大小上限
  max_backups: 10                    # 保留文件数
  max_age_days: 30                   # 保留天数

storage:
  data_dir: "data"                   # 数据根目录
  repos_dir: ""                      # 仓库存储目录（默认 <data_dir>/repos）
  backup_dir: ""                     # 默认本地备份目录（默认 <data_dir>/backups）；实际备份路径在「仓库备份」页维护
  cert_dir: ""                       # 证书目录（默认 <data_dir>/certs）
  secret_dir: ""                     # 密钥目录（默认 <data_dir>/secrets）

database:
  driver: sqlite                     # sqlite | mysql | postgres
  dsn: ""                            # SQLite 为文件路径；MySQL/PostgreSQL 为标准 DSN

svn:
  bin_dir: ""                        # Subversion 可执行文件目录；留空使用 PATH

network:
  listen_host: "0.0.0.0"             # svn:// 与 http(s):// 共用的监听地址
  location_path: /svn                # svn:// 与 http(s):// 共用的访问路径前缀

svnserve:
  enabled: true                      # 是否启用 svn://
  port: 3690                         # 监听端口

apache:
  http_enabled: false                # 是否启用 HTTP
  http_port: 80
  https_enabled: false               # 是否启用 HTTPS
  https_port: 443
  force_https: false                 # HTTP 强制跳转 HTTPS
  server_name: localhost             # 站点域名（同时用于 ServerName、检出 URL、Realm）
  mode: managed                      # managed（托管 httpd）| external（外部 Apache）
  binary: httpd                      # httpd 可执行文件
  server_root: ""                    # Apache 根目录
  modules: []                        # 模块列表（自动探测）
  include_file: ""                   # external 模式生成的 include 配置文件
  reload_command: []                 # external 模式重载命令
  test_command: []                   # external 模式配置检测命令

components:
  download_mirror: ""                # 组件下载镜像前缀，如 https://gh-proxy.com/

runtime:
  run_user: ""                       # Linux 运行身份（svnserve/httpd/仓库文件属主）
  run_group: ""

acme:
  enabled: false                     # 是否启用 ACME 自动申请（离线环境保持 false，仅手动上传）
  email: ""                          # ACME 账户邮箱
  directory_url: https://acme-v02.api.letsencrypt.org/directory
  renew_before_days: 30              # 提前续签天数
  alert_before_days: 15              # 提前告警天数

hooks:
  default_timeout_seconds: 30        # 钩子默认超时
  max_output_kb: 64                  # stdout/stderr 捕获上限
  default_allow_revprop_change: false # 新仓库默认是否允许修改提交日志

retention:
  audit_log_days: 180                # 审计日志保留天数
  hook_log_days: 30                  # 钩子执行日志保留天数
  backup_keep_default: 7             # 默认备份保留份数

alert:
  webhook_url: ""                    # 告警 Webhook（JSON POST），留空不推送
```

---

## 目录结构

```
svn-server-next/
├── cmd/
│   └── svn-server-next/
│       └── main.go                 # 程序入口（serve / hook-runner / reset-admin）
├── internal/
│   ├── api/                        # HTTP API 处理器（仓库、账号、钩子、备份、证书、告警、系统等）
│   ├── autostart/                  # 开机自启（Windows / Linux systemd）
│   ├── components/                 # Subversion / Apache 在线安装、升级、卸载、版本检测
│   ├── config/                     # 配置加载、持久化与默认值
│   ├── backupstore/                # 本地与 SMB / FTP / FTPS / SFTP / WebDAV 备份存储
│   ├── core/                       # 核心业务（仓库、权限、账号、钩子、备份、证书、告警、调度）
│   ├── logx/                       # 日志初始化与轮转
│   ├── model/                      # GORM 数据模型与数据库迁移
│   ├── secret/                     # 加密密钥存储（AES-GCM）
│   ├── service/                    # svnserve / Apache 进程管控、端口监控、登录日志与客户端操作扫描
│   └── svn/                        # 官方 SVN 命令行封装
├── web/
│   ├── embed.go                    # 前端静态资源嵌入
│   ├── src/
│   │   ├── views/                  # 页面（Dashboard / Repos / RepoDetail / Accounts / Hooks / Backups / Certs / Audit / Settings）
│   │   ├── components/             # 公共组件（AlertCenter / RepoDelete / BackupTable / CodeEditor 等）
│   │   ├── api.js                  # HTTP 客户端与工具函数
│   │   ├── router.js               # 路由
│   │   └── store.js                # 全局状态
│   └── package.json
├── scripts/                        # 构建与打包脚本
├── docs/images/                    # README 界面截图
├── config.yaml                     # 运行时配置文件（运行后生成）
├── data/                           # 运行时数据目录（仓库、备份、证书、配置、日志、数据库）
├── go.mod / go.sum
├── LICENSE
└── README.md
```

---

## 安全与设计约束

1. **不修改原生 SVN 仓库格式**：所有仓库操作基于官方 `svnadmin` / `svnlook` 命令，保证仓库兼容性；仓库可脱离本平台用原生 SVN 工具访问
2. **不创建任何目录链接**：外部目录仓库通过内部 `serve-root` 统一对外提供服务，不会在用户仓库目录中创建符号链接/目录联接，杜绝"误以为是两份文件从而误删"的风险
3. **删除需二次确认**：删除仓库需输入仓库名称确认，并可显式选择"仅移除管理"还是"永久删除数据目录"
4. **权限文件独占维护**：平台自动生成并维护 `passwd`、`authz-svn`、`authz-http`、`htpasswd` 与 Apache 配置，请勿手动修改，修改后会被覆盖
5. **钩子安全**：
   - 钩子入口脚本固定，仅调用 `hook-runner`，业务逻辑全部在受控执行器中运行
   - 阻断类钩子（`pre-*`、`start-commit`）内部基础设施失败时默认 fail-closed（防止误放行）
   - 通知类钩子失败不影响提交结果
   - 超时自动终止子进程
6. **密钥隔离**：敏感信息加密存储在独立 secret 目录，页面不回显明文，仅在钩子执行时注入环境变量
7. **ACME 离线友好**：离线环境可关闭 ACME 仅使用手动上传证书
8. **服务重载保护**：配置变更生成与重载失败时保留原配置，避免服务挂死
9. **并发保护**：同一仓库的备份/恢复/改名/删除互斥执行

---

## 常见问题 FAQ

<details>
<summary><b>Q1：启动后页面能打开，但提示"未检测到 svnadmin/svnlook"？</b></summary>

进入 **系统设置 → 运行组件**，填写本机 Subversion 所在目录（包含 `svnadmin`、`svnserve`、`svnlook` 的目录），或点击「在线安装」。保存后系统会自动重新检测。
</details>

<details>
<summary><b>Q2：忘记管理员密码怎么办？</b></summary>

在服务器上执行：

```bash
./svn-server-next reset-admin --config /path/to/config.yaml
```

命令会重置 `admin` 密码并输出新密码。
</details>

<details>
<summary><b>Q3：Linux 上运行组件在线安装提示失败怎么办？</b></summary>

- 确认目标目录可写，且不要指向 `/usr`、`/etc`、`/bin`、`/lib`、`/var` 等系统目录（程序会自动改用数据目录下的默认路径）
- 确认服务器能够访问软件源；如需代理可配置 `components.download_mirror`
- 可在 **系统设置 → 运行组件** 查看具体检测/安装错误信息
</details>

<details>
<summary><b>Q4：为什么我的仓库显示"保留原目录"？</b></summary>

该仓库是通过"扫描已有仓库"导入时选择了 **维持原有仓储目录**，平台仅将其纳入管理而不复制数据。其存储路径保持不变，权限、钩子、备份等能力与其他仓库完全一致。
</details>

<details>
<summary><b>Q5：如何在插件层（TortoiseSVN 等）看到中文阻断提示？</b></summary>

所有 `pre-*` 阻断钩子的提示信息会将中文说明写入 stderr，SVN 客户端会原样透传显示。
</details>

<details>
<summary><b>Q6：告警中心的告警如何处理？</b></summary>

点击顶栏铃铛图标或工作台"未处理告警"卡片进入告警中心，可单条或批量"标记已读"/"标记已处理"；当对应服务恢复正常时，系统也会自动将该来源的告警标记为已处理。
</details>

---

## License

[MIT License](LICENSE) © 2026 zeng jiangbin
