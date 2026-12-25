# Nook

Nook 是一个用 Go 写的、**与 Komga 协议兼容**的自托管漫画库服务，数据模型与 Komga 对齐（类似 EPUB 的"一个文件 = 一本书"）：

- **一个压缩包 = 一本书（book）**：不管压缩包内部有多少层子文件夹，都只算这一本书；所有图片按**完整路径自然排序**（`第1话/`、`第2话/`、`第10话/`，`Ch.1`、`Ch.2`）拼成这本书的页面流，不会把每个子文件夹都拆成单独的封面；
- **卷内章节导航（对齐 Komga 的 EPUB 方法）**：展示层每卷只有一个封面（一个压缩包），同时像 Komga 给 EPUB 生成目录（TOC）一样，Nook 为每个压缩包生成符合 Readium WebPub/DiViNa 规范的清单：`GET /api/v1/books/{id}/manifest` 的 `toc` 列出卷内章节（来自压缩包内子文件夹）及对应起始页，Nook 网页阅读器直接读取这份 `toc` 做章节目录；标准 Komga 漫画客户端（Mihon/Panels 等）仍按 Komga 的 DiViNa 模型只看到"一本一卷"连续阅读；
- **原文件下载链（兼容第三方 App 的"子目录"）**：除了逐页接口，Nook 完整实现了 Komga 的原文件下载链路：`GET /api/v1/books/{id}` 返回 Komga 规范的 `fileName` 与 `url`，`GET /api/v1/books/{id}/file`（及 `/file/{fileName}`）下载原始压缩包并支持 HTTP Range，`GET /opds/v1.2/books/{id}` 提供单本 OPDS 入口与 acquisition 链接。像「悠长漫影」这类会优先拉取原文件、再用自己的 ZIP 引擎解析压缩包结构的阅读器，拿到原始 CBZ 后即可像读本地文件一样在目录抽屉里显示卷内「子目录」；只有当客户端回落逐页 API 时才只剩连续的页面流；
- **直接包含压缩包的文件夹 = 一个系列（series）**：例如 `海贼王/vol1.cbz`、`海贼王/vol2.cbz` 同属系列"海贼王"；不同目录（包括嵌套目录）各自独立成系列，不会混在一起；直接放在资料库根目录的压缩包各自成系列（系列名 = 压缩包名）；
- **不自动建库**：程序不会默认把 `comics` 或任何目录当成资料库；首次打开网页创建管理员后，在 **管理 → 资料库** 中手动添加资料库根目录，可直接用「浏览…」在服务器目录树里选文件夹；
- **元数据管理**：自动读取压缩包里的 `ComicInfo.xml`（标题、系列、作者、简介、出版社、标签、语言、发售日、阅读方向等），可在网页端编辑系列/章节元数据，支持字段级**锁定**（锁定后重新扫描或刷新元数据不会覆盖）；
- **真正的维护操作**：`扫描`（增量）、`重新分析`（重新解析页面/尺寸）、`刷新元数据`（重新读取 ComicInfo）、`清空回收站`（永久清除已丢失章节记录）；
- 完整的**账号系统**（多用户、管理员/普通用户、bcrypt 密码、网页会话、Basic Auth、API Key）；
- 每用户独立的**阅读进度云端同步**（网页阅读器和手机阅读器共用一份进度，含 Tachiyomi 系列进度接口）；
- 兼容 Komga 的 **REST API**（`/api/v1`、`/api/v2`）、**OPDS 1.2** 与内置 Web 阅读器；
- 单二进制、纯 Go（不需要 CGO），自带嵌入式 Web UI（含元数据编辑），一个 `Dockerfile` 即可运行。

---

## 目录

1. [快速开始](#快速开始)
2. [扫描与分组规则](#扫描与分组规则)
3. [首次登录](#首次登录)
4. [手机阅读器连接](#手机阅读器连接)
5. [阅读进度同步](#阅读进度同步)
6. [配置项](#配置项)
7. [API 与协议兼容范围](#api-与协议兼容范围)
8. [常见问题](#常见问题)
9. [GitHub Actions 手动构建（GHCR）](#github-actions-手动构建ghcr)
10. [开发与测试](#开发与测试)

---

## 快速开始

> 本仓库已包含 `Dockerfile`、`docker-compose.yml` 与手动构建工作流 `.github/workflows/docker-publish.yml`。构建和运行需要 Docker / Docker Compose。

### 方式一：docker compose（推荐）

```bash
# 1. 准备目录（comics 只是可选的数据挂载点，不会被自动当成资料库）
mkdir -p comics data
# 把 .cbz / .zip / .cbr / .rar 漫画压缩包放进 comics/（可以有子文件夹）

# 2. 启动（首次会编译镜像）
docker compose up -d --build

# 3. 打开网页
#    http://localhost:25600
#    首次访问：创建管理员账号 → 管理 → 资料库 → 添加资料库 → 点「浏览…」选择容器内的 /comics（或其子目录）→ 扫描
```

默认配置在 `docker-compose.yml` 里：

| 项 | 默认值 |
| --- | --- |
| 数据目录（宿主机） | `./data` → 容器 `/data`（SQLite 数据库、缩略图缓存） |
| 漫画目录（宿主机） | `./comics` → 容器 `/comics`（仅为方便挂载，**不会自动建库**，需在网页选择） |
| 管理员账号 | 不预置，第一次打开网页时创建，见下文"首次登录" |

### 方式二：docker run

```bash
docker build -t nook:latest .

docker run -d \
  --name nook \
  --restart unless-stopped \
  -p 25600:25600 \
  -v /你的/comics:/comics \
  -v /你的/data:/data \
  nook:latest
```

Windows（PowerShell）把 `/你的/comics` 换成类似 `D:\Comics` 的绝对路径即可：

```powershell
docker run -d --name nook --restart unless-stopped -p 25600:25600 `
  -v "D:\Comics:/comics" -v "D:\KomgaData:/data" `
  nook:latest
```

启动后容器会：

1. 初始化数据库（不预置任何账号，管理员在第一次打开网页时创建）；
2. **不会**自动创建任何资料库：首次用管理员登录网页后，在 **管理 → 资料库 → 添加资料库** 里选择目录（可点「浏览…」选取 `/comics` 或其中的子文件夹），再点「扫描」；
3. 之后如果设置了 `SCAN_ON_STARTUP=true`（镜像默认开启）或 `SCAN_INTERVAL_MINUTES`，启动/定时会扫描**你已经添加的**资料库；没有资料库时什么都不做。

> `/comics` 只是镜像内置的一个挂载点/空目录，方便 `docker run -v` 使用；不挂载或不放东西也完全可以。镜像内置健康检查 `GET /api/v1/health`，`docker ps` 的 STATUS 会显示 `healthy`。

### 方式三：拉取 GitHub Actions 构建好的镜像（GHCR）

仓库内置了一个**只手动触发**的 GitHub Actions 工作流，会把多平台镜像推送到 GitHub Container Registry：

```bash
# 把 <owner>/<repo> 换成你的 GitHub 用户名小写 / 仓库名小写，如 ghcr.io/alice/komga:latest
docker pull ghcr.io/<owner>/<repo>:latest

docker run -d --name nook --restart unless-stopped -p 25600:25600 \
  -v /你的/comics:/comics -v /你的/data:/data \
  ghcr.io/<owner>/<repo>:latest
```

首次使用前需要先在 GitHub 上手动运行一次工作流，详见 [GitHub Actions 手动构建（GHCR）](#github-actions-手动构建ghcr)。

### 本地直接运行（不用 Docker）

需要 Go 1.26+：

```bash
go run ./cmd/nook -data-dir ./data
# 打开 http://localhost:25600 创建管理员 → 管理 → 资料库 → 添加（浏览选择漫画目录）→ 扫描
# 可选：-scan-on-startup / -scan-interval-minutes 60 / -memory-limit-mb 128
```

---

## 扫描与分组规则

数据模型与 Komga 保持一致（和 Komga 把 EPUB 当作"一个文件 = 一本书"是同一个思路）：

> **每个压缩包 = 一本书（book）**，压缩包内部的所有图片（不管嵌套了多少层子文件夹）都只是这本书的页面；
> **每个直接包含压缩包的文件夹 = 一个系列（series）**。

### 例 1：多章节合集压缩包

`comics/海贼王/合集.cbz`：

```
合集.cbz
├── 第1话/
│   ├── 001.jpg
│   └── 002.jpg
├── 第2话/
│   ├── 001.jpg
│   └── 002.jpg
├── 第10话/
│   └── 001.jpg
├── 封面.jpg
└── 说明.txt
```

扫描后：

| 系列 | 书（压缩包） | 页面 | 页数 |
| --- | --- | --- | --- |
| `海贼王` | `合集` | `封面.jpg`、`第1话/001.jpg`、`第1话/002.jpg`、`第2话/001.jpg`、`第2话/002.jpg`、`第10话/001.jpg` | 6 页 |

- 压缩包内**不会再拆出多个章节/封面**：`第1话`、`第2话`、`第10话` 只是这一本书的页面来源，整本 `合集.cbz` 就是 1 本书、1 个封面；
- 就像 Komga 的 EPUB 一本书可以带 TOC 目录一样，`GET /api/v1/books/{id}/manifest`（以及 `/manifest/divina`）返回的 WebPub/DiViNa 清单里，`toc` 会列出本卷章节：`第1话`（指向第 1 页）、`第2话`（指向第 3 页）、`第10话`（指向第 4 页）；在 **Nook 网页阅读器**（手机浏览器 / 桌面）打开这一本后，目录抽屉的「**本卷章节**」就是读取这份 `toc`，点击即可跳到该章节第一页，顶栏也会显示当前章节名；
- 章节的划分规则：**每个直接包含图片的子文件夹 = 一个章节**（如 `第1话/`、`第3话/上/`、`第3话/下/`）；散落在压缩包根目录的图片归入开头的「卷首」；如果所有图片都在同一个文件夹里（没有可分的章节），则不显示章节列表；若所有章节都在同一个包装文件夹下（如 `作品名/第1话/`、`作品名/第2话/`），章节标题会自动省略这层公共文件夹；
- 这些章节只是**同一本书内的页面区段**（清单 `toc` 中的条目，指向 `/api/v1/books/{id}/pages/{起始页}`；另有 Nook 扩展接口 `GET /api/v1/books/{id}/chapters` 给出 `title/startPage/pageCount`，供旧缓存兜底），不会产生额外的书/封面；阅读进度仍按整卷的一页记录，跨设备继续读同一页；
- 页面按**完整路径自然排序**：先按目录/文件名自然序（`第1话` → `第2话` → `第10话`，`Ch.2` 在 `Ch.10` 前，`002.jpg` 在 `010.jpg` 前），再按文件顺序；根目录的 `封面.jpg` 排在最前，所以它自然成为这本书的封面；
- 忽略规则命中的文件（如 `说明.txt`、`Thumbs.db`、`__MACOSX/`）不参与页面。

### 例 2：嵌套子文件夹

```
合集.cbz
├── 第3话/
│   ├── 上/
│   │   ├── 001.jpg
│   │   └── 002.jpg
│   └── 下/
│       └── 001.jpg
└── 第4话/
    └── 001.jpg
```

仍然只有 **1 本书、4 页**，顺序为 `第3话/上/001.jpg`、`第3话/上/002.jpg`、`第3话/下/001.jpg`、`第4话/001.jpg`。子文件夹只影响页面顺序，不会多出书或封面。

### 例 3：单章节压缩包

```
vol1.cbz
├── 001.jpg
├── 002.jpg
└── 003.jpg
```

同样是 1 本书、3 页。

### 系列是怎么分组的

| 压缩包位置 | 分组结果 |
| --- | --- |
| `comics/海贼王/vol1.cbz`、`comics/海贼王/vol2.cbz`、`comics/海贼王/合集.cbz` | 同一个系列，系列名 = 直接父文件夹名 `海贼王`；按 `vol1`、`vol2`、`合集` 的编号/自然序排列 |
| `comics/另一部.cbz`（直接放在资料库根目录） | 单独成一个系列，系列名 = 压缩包名（去掉扩展名）`另一部` |
| `comics/海贼王/番外/x.cbz` | 单独成一个系列，系列名 = 它的直接父文件夹名 `番外`（不会合并进 `海贼王`） |

- 系列内多本书：能解析出有效编号的（`v01`、`vol2`、`第3卷`、`Ch.5` 或 ComicInfo 的 `Number`）按编号升序；编号相同/缺失/不严格递增时按压缩包相对路径自然排序，并统一重排 `numberSort = 1..N`，保证阅读器里"下一本/上一本"和卷号顺序一致。
- 同一文件夹下不同系列不会混入：分组键是"压缩包的直接父目录"，不同目录完全隔离。

### 支持的文件格式与忽略规则

- 漫画压缩包：`.cbz`、`.zip`、`.cbr`、`.rar`（ZIP 支持 UTF-8 文件名，非 UTF-8 的中文（GBK/GB18030）文件名会自动转换修复；RAR 使用纯 Go 解码，RAR4/RAR5 均支持，固实压缩包会稍慢）。
- 图片：`.jpg/.jpeg/.jfif`、`.png`、`.webp`、`.gif`、`.bmp`、`.avif`、`.tif/.tiff`、`.heic/.heif`、`.jxl`（阅读器无法显示的格式会原样提供原始字节，由客户端处理）。
- 自动忽略：任何以 `.` 开头的目录/文件、`__MACOSX/`、`._*`、`Thumbs.db`、`desktop.ini`、`@eaDir/`、`#recycle/`、`$RECYCLE.BIN/`、`System Volume Information/`、`lost+found/` 以及非图片文件（`说明.txt`、`ComicInfo.xml` 等）。
- 每本书的**第 1 页**用于生成书封面，系列封面取系列第一本书的封面；Web UI 和 `/thumbnail` 接口使用同一份缓存。

### 重新扫描与进度保护

- 重新扫描是增量的：压缩包大小和修改时间都没变的，直接复用已有解析结果（不重新打开压缩包）；新增/修改的压缩包才会重新解析，并自动按有界并发（最多 4 个 worker）处理，大库扫描更快。
- 删除或改名的书只做**软删除**（不再显示、进度保留）；文件恢复后书 ID 不变，原来的阅读进度会自动回来。空系列同样会被隐藏而不是删除。
- 重扫是单事务落库，不会出现"扫到一半断掉导致库残缺"。
- 升级旧数据：启动/扫描时会自动删除旧版本按子文件夹拆出的虚拟章节记录（`chapter_path` 非空的行），每本书重新归一为"一个压缩包一本书"，不会影响已有资料库与账号。
- 首次扫描后如需再次扫描：
  - 网页：管理（Admin）→ 资料库 → 扫描；
  - 接口：`POST /api/v1/libraries/{id}/scan`；
  - 或设置 `SCAN_INTERVAL_MINUTES=60` 定时自动重扫。

---

## 元数据、ComicInfo 与维护功能

### 自动读取 ComicInfo.xml

扫描压缩包时会自动查找 `ComicInfo.xml`（优先使用压缩包根目录的；如果根目录没有、内部只有一个嵌套的也会作为回退），导入以下字段到书/系列元数据：

- `Title`（章节标题）、`Number`（章节号）、`Summary`（简介）、`Publisher`（出版社）
- `Writer` / `Penciller` / `Inker` / `Colorist` / `Letterer` / `CoverArtist` / `Editor` / `Translator`（作者，带角色）
- `Genre`、`Tags`（合并为标签）、`LanguageISO`（语言）、`Year`/`Month`/`Day`（发售日）
- `Manga`（系列阅读方向：`YesAndRightToLeft` → 从右到左）

单个系列第一话的简介/出版社/语言会在系列元数据为空时自动补全；没有 ComicInfo 的漫画照常使用压缩包/文件夹名和目录名作为标题。

### 网页端编辑与字段锁

- **系列详情页 → 编辑元数据**（管理员）：可修改标题、排序标题、连载状态、阅读方向、出版社、语言、年龄分级、题材、标签、简介；
- **章节列表每一行右侧的铅笔按钮**（管理员）：可修改章节标题、章节号、排序号、出版社、语言、发售日、年龄分级、作者、标签、简介；
- 保存时，被修改的字段会自动打上**锁**（`metadata_locks`），之后重扫、刷新 ComicInfo 或重新分析都不会覆盖该字段；未修改/未锁定的字段仍可继续从文件自动更新；
- 系列编辑弹窗和章节编辑弹窗都带「**从 ComicInfo 刷新**」按钮，可立即重新读取压缩包里的元数据。

### 维护操作（管理 → 资料库，或 API）

| 操作 | 网页入口 | 作用 |
| --- | --- | --- |
| 扫描 | 管理 → 资料库 → 扫描 / 资料库页 | 增量扫描：新文件解析、变化文件重解析、消失文件软删除（进度保留） |
| 刷新元数据 | 管理 → 资料库 → 刷新元数据 | 重新读取所有压缩包里的 `ComicInfo.xml`，只更新未锁定字段 |
| 重新分析 | 管理 → 资料库 → 重新分析 | 强制重新打开每个压缩包，重建页面清单、图片尺寸、页数等 |
| 清空回收站 | 管理 → 资料库 → 清空回收站 | **永久删除**已丢失章节的记录及其阅读进度，并删除没有任何章节的系列（不改动磁盘文件） |

单本/单个系列也有对应接口（见下方 API 表）。对象不存在或压缩包损坏时返回明确错误信息；正常操作返回 `202`（与 Komga 的异步语义一致，Nook 在返回前同步完成操作）。

> 从旧版 **Komga Lite** 升级：启动时会自动把 `data/komga.db` 重命名为 `data/nook.db` 并增量迁移表结构；章节/系列 ID 的生成盐值保持不变，已有阅读进度可以继续使用。

---

## 首次登录

网页地址：`http://localhost:25600`（或 `http://服务器IP:25600`）。

- **第一次打开网页**：数据库里还没有任何用户，页面会显示「创建管理员账号」表单，填写邮箱和密码（至少 6 位，需二次确认）后提交，即可创建管理员并自动登录。
  - 系统**不预置默认账号或密码**，也没有初始密码文件；初始化接口 `POST /api/v1/auth/setup` 只在数据库没有任何用户时可用，一旦创建过账号就永久返回 409。
- 管理员登录后建议在 **右上角头像 → 账号** 里修改密码，并可在此页面创建 **API 密钥**。
- **用户管理**在 **管理 → 用户**：可新建普通用户、改角色、重置密码、删除用户。每个用户的数据（尤其是阅读进度）完全隔离。
- 创建用户时如果只选了 `ADMIN` 角色也会自动带上 `USER` 角色（与 Komga 一致）。

---

## 手机阅读器连接

### Mihon / Tachiyomi（Komga 扩展）

1. 在手机上安装支持扩展的版本（Mihon、TachiyomiSY 等）；
2. 进入 **浏览 / 扩展**，安装扩展仓库里的 **Komga** 扩展（`Komga` source）；
3. 在 **来源** 里打开 **Komga**，填写：
   - **地址（Address）**：`http://服务器IP:25600`（不需要末尾的 `/`，例如 `http://192.168.1.10:25600`；如果你用了反向代理/HTTPS 就填代理地址）
   - **邮箱 / 用户名**：你的账号邮箱（第一次打开网页时创建的那个）
   - **密码**：该账号的密码
4. 保存后即可在"浏览"里看到系列；点进系列能看到**书（章节）列表**——每本书就是上文所说的一个压缩包，整本可点开阅读，也可用"下一本/上一本"切换。读完到最后一页（或手动标记已读）会写回进度。

> 扩展走的是 Komga 的 `/api/v1/...` HTTP Basic 接口；服务端的 `GET /api/v1/series`、`/api/v1/series/{id}/books`、`/api/v1/books/{id}/pages`、页面图片、`/api/v1/books/{id}/read-progress` 等接口和 DTO 字段都按 Komga 的形状实现，`next`/`previous` 和 Tachiyomi 进度接口也一并支持。

### Panels（iOS / Android）、其他 Komga 客户端

- 类型选 **Komga**，服务器地址 `http://服务器IP:25600`，填邮箱和密码（Basic Auth）即可。
- 网页端与手机端读的是**同一份阅读进度**。

### OPDS 客户端

- 目录地址：`http://服务器IP:25600/opds/v1.2/catalog`（`/opds` 会 302 跳转过来），认证方式为 HTTP Basic（邮箱 + 密码）。
- 支持：继续阅读（Keep reading）、全部系列、搜索（OpenSearch 描述）、资料库、最新书籍、书单、系列详情（带 PSE 分页扫描流）、按页取图 `/opds/v1.2/books/{id}/pages/{page}`。

### API 密钥（可选）

在 网页 → 头像 → 账号 → **API 密钥** 新建密钥，明文只显示一次（形如 `kmg_...`）。之后可用：

```bash
curl -H "X-API-Key: kmg_你的密钥" http://127.0.0.1:25600/api/v1/series
```

（也支持 `Authorization: Bearer <key>`；会话 token 可用 `X-Auth-Token` 请求头或 `komga_session` Cookie。）

### 反向代理注意

- 如果放在 Nginx/Caddy 后面，请转发 `Host` 与 `X-Forwarded-Proto`（OPDS 链接根据这两个头拼绝对地址）。
- 若发现登录后刷新又回到登录页，检查代理是否把 `Cookie` 丢了；本地调试请用 `http://`（没有开启强制 HTTPS 跳转）。

---

## 阅读进度同步

- 每个用户 × 每个章节（book）一条进度：`page`（1 开始）、`completed`、`readDate`、`deviceId`/`deviceName`。
- 翻到最后一页会自动标记为已完成；也可以显式 `{"completed": true}`。
- 服务端提供 4 层接口，覆盖原版 Komga 与 Tachiyomi 扩展的用法：

| 用途 | 接口 |
| --- | --- |
| 单章节进度（读 / 写 / 删） | `GET/PATCH/DELETE /api/v1/books/{id}/read-progress` |
| 系列批量标已读 / 标未读 | `POST/DELETE /api/v1/series/{id}/read-progress` |
| 系列 Tachiyomi 进度（v2） | `GET/PUT /api/v2/series/{id}/read-progress/tachiyomi` |
| 系列 Tachiyomi 进度（v1） | `GET/PUT /api/v1/series/{id}/read-progress/tachiyomi` |
| 书单 Tachiyomi 进度 | `GET/PUT /api/v1/readlists/{id}/read-progress/tachiyomi` |

- **Web 阅读器**（内置）：纵向滚动 / 单页翻页、从右到左（日漫）模式、页宽调节、章节目录抽屉（**本卷章节** + 系列卷目）、上一话/下一话。
  - 翻页时会**自动保存进度**（防抖 650ms；关闭页面/切后台时用 `keepalive` 再兜底提交一次）；顶部状态会显示"已同步 HH:MM · 同步中… · 同步失败 · 重试"。
  - 阅读偏好（模式/方向/宽度）保存在浏览器本地 `localStorage`。
- 在手机阅读器里读的进度，刷新网页或下次打开会直接定位到那一页；反之亦然。
- 批量脚本里可以循环调用 `PATCH /api/v1/books/{id}/read-progress`，或整系列调用 `POST /api/v1/series/{id}/read-progress` 一键标记已读。

---

## 配置项

全部通过环境变量（Docker）或同名命令行参数（`-port` 等）配置，环境变量优先规则见下：命令行参数未显式指定时读取环境变量。

| 环境变量 | 命令行参数 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `PORT` | `-port` | `25600` | HTTP 监听端口 |
| `HOST` | `-host` | 空（所有网卡） | 监听地址，如 `127.0.0.1` |
| `DATA_DIR` | `-data-dir` | `./data`（镜像内 `/data`） | 数据库 `nook.db`（升级时自动从旧 `komga.db` 迁移）、缩略图缓存 `thumbnails/` |
| `SCAN_ON_STARTUP` | `-scan-on-startup` | `false`（镜像内 `true`） | 启动后后台扫描**已添加的**资料库（没有资料库时不会自动创建） |
| `SCAN_INTERVAL_MINUTES` | `-scan-interval-minutes` | `0`（关闭） | 定时重扫间隔（分钟），启动 5 秒后先扫一次再周期执行 |
| `MEMORY_LIMIT_MB` | `-memory-limit-mb` | `128`（`0` 关闭） | Go 软内存上限（MiB），配合更积极的 GC 与扫描/缩略图后归还内存，降低常驻占用 |
| `SERVER_NAME` | — | `Nook` | `/api/v1/server/info` 与页面显示的服务器名 |
| `TZ` | — | `Asia/Shanghai`（镜像内） | 时区 |

> 不再有 `ADMIN_EMAIL` / `ADMIN_PASSWORD` 环境变量：全新实例第一次打开网页时由你创建管理员账号，之后在网页或 API 中改密、增删用户。
> 也没有 `LIBRARY_DIR` / `LIBRARY_NAME` / `AUTO_LIBRARY`：程序**不会自动把任何目录（包括 `/comics`）当作资料库**。资料库全部在网页 **管理 → 资料库** 里手动添加/编辑/删除，root 必须指向容器内可访问的真实目录（Docker 部署就是你映射进来的目录，如 `/comics` 或其子目录；本地运行就是本机路径）；弹窗里点「浏览…」可以直接在服务器目录树中选文件夹（管理员接口 `GET /api/v1/filesystem?path=`）。

### 数据持久化与备份

只需备份挂载出来的 `data/` 目录：

- `data/nook.db`（及运行时的 `-wal`/`-shm`）：用户、资料库、系列/书籍、元数据及锁定、页面信息、阅读进度、书单、集合、API 密钥哈希；
- `data/thumbnails/`：可再生的缩略图缓存（删掉会自动重建，变慢一点而已）。

> 容器默认以 root 运行，这样无论宿主机挂载目录属于哪个用户都能正常读写 `/data` 和 `/comics`。若你想指定运行用户，可在 `docker run` 加 `--user UID:GID`（需保证该用户对两个挂载目录有读写权限）。

---

## API 与协议兼容范围

以下端点已实现并通过端到端测试（`internal/api/api_test.go`、`internal/api/metadata_test.go`）。已覆盖核心漫画库管理能力：扫描/分析、元数据读写与锁定、阅读进度、书单/集合、用户与 API 密钥、OPDS 1.2。未列出的原版端点/能力（如外部文件导入、Kobo / KOReader 同步、OAuth 第三方登录、细粒度库共享/年龄分级过滤、EPUB/PDF 书库、WebSocket 实时推送）未实现。`analyze`、`metadata/refresh`、`empty-trash` 会真正执行对应操作（返回 `202`）。

### 认证与账号

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/health` | 健康检查 `{"status":"UP"}`（免认证） |
| `GET` | `/api/v1/server/info` | `{name, version, hasAdmin, apiVersion}`（免认证） |
| `POST` | `/api/v1/auth/setup` | 仅当系统还没有任何用户时可用：JSON `{email,password}` 创建首位管理员并登录（`201`），已初始化后返回 `409` |
| `POST` | `/api/v1/auth/login` | JSON `{email,password}` → `{token,user}` + 设置 `komga_session` Cookie |
| `POST` | `/login` | 表单登录（浏览器页面） |
| `POST` | `/api/v1/auth/logout` | 注销当前会话 |
| `POST` | `/api/v1/auth/password` | 修改自己的密码 `{oldPassword,newPassword}` |
| `GET` | `/api/v2/users/me`、`/api/v1/users/me` | 当前用户信息（含 `roles`） |
| `PATCH` | `/api/v2/users/me/password` | 修改自己的密码 |
| `GET/POST` | `/api/v2/users/me/api-keys` | 列出（脱敏 `******` + `prefix`）/ 创建 API 密钥（明文仅创建时返回） |
| `DELETE` | `/api/v2/users/me/api-keys/{keyId}` | 撤销 API 密钥 |
| `GET/POST` | `/api/v2/users` | 用户列表（分页/搜索）/ 新建 |
| `PATCH/DELETE` | `/api/v2/users/{id}` | 改角色/邮箱 / 删除（禁止删除或降级最后一个管理员、禁止删除自己） |
| `PATCH` | `/api/v2/users/{id}/password` | 管理员重置他人密码 |

未认证访问 `/api/**`、`/opds/**` 返回 `401` 并带 `WWW-Authenticate: Basic realm="Komga", charset="UTF-8"`。需要管理员的接口对普通用户返回 `403`。

### 资料库 / 系列 / 书籍

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET/POST` | `/api/v1/libraries` | 列表（非管理员不返回 `root`）/ 新建 |
| `GET/PATCH/PUT/DELETE` | `/api/v1/libraries/{id}` | 详情 / 修改 / 删除 |
| `POST` | `/api/v1/libraries/{id}/scan` | 同步扫描并返回 `ScanResult`（页面数、新书数、移除数、耗时、警告） |
| `POST` | `/api/v1/libraries/{id}/analyze` | 强制重新解析该库所有压缩包（页面/尺寸/页数），`202`（管理员） |
| `POST` | `/api/v1/libraries/{id}/metadata/refresh` | 重新读取所有压缩包内的 `ComicInfo.xml`，更新未锁定字段，`202`（管理员） |
| `POST` | `/api/v1/libraries/{id}/empty-trash` | 永久删除软删除的书籍记录及空系列，`202`（管理员） |
| `GET/POST` | `/api/v1/series`、`/api/v1/series/list` | 系列列表：`search`、`library_id`、`read_status`、`status`、`sort`、分页 |
| `GET` | `/api/v1/series/{latest,new,updated}` | 最新/新增/更新系列 |
| `GET` | `/api/v1/series/{id}` | 系列详情（含 `booksCount/booksReadCount/booksInProgressCount/booksUnreadCount`、`booksMetadata`） |
| `GET/PATCH` | `/api/v1/series/{id}/metadata` | 读取 / 修改系列元数据（标题、排序标题、状态、简介、阅读方向、出版社、年龄分级、语言、题材、标签，含字段锁）（PATCH 需管理员） |
| `POST` | `/api/v1/series/{id}/analyze`、`/metadata/refresh` | 重新分析系列压缩包 / 刷新系列内 ComicInfo 元数据，`202`（管理员） |
| `GET` | `/api/v1/series/{id}/thumbnail` | 系列封面（JPEG） |
| `GET` | `/api/v1/series/{id}/books` | 系列下的书籍列表（每本书对应一个压缩包） |
| `POST/DELETE` | `/api/v1/series/{id}/read-progress` | 整个系列标已读 / 标未读 |
| `GET/PUT` | `/api/v1|v2/series/{id}/read-progress/tachiyomi` | 系列 Tachiyomi 进度（`lastBookNumberSortRead`、`lastReadContinuousNumberSort`、`maxNumberSort`、v1 `lastReadContinuousIndex`） |
| `GET` | `/api/v1/series/{id}/collections` | 系列所属集合 |
| `GET` | `/api/v1/books`、`/api/v1/books/latest`、`/api/v1/books/ondeck` | 书籍列表（`search/library_id/read_status/series_id/sort` 等）/ 最新 / 在读 |
| `POST` | `/api/v1/books/list` | 按 Komga `BookSearch` 条件查询书籍（`condition` 的 `allOf`/`anyOf` 及 `seriesId`、`libraryId`、`mediaStatus`、`readStatus`、`deleted`、`title`、`tag` 等，支持 `unpaged/page/size/sort`）；`series/list` 同样支持 `SeriesSearch` 条件 |
| `GET` | `/api/v1/books/{id}`、`/previous`、`/next` | 单本详情 / 同系列上一话、下一话 |
| `GET/PATCH` | `/api/v1/books/{id}/metadata` | 读取 / 修改章节元数据（标题、简介、章节号、排序号、发售日、作者、标签、出版社、语言、年龄分级，含字段锁）（PATCH 需管理员） |
| `POST` | `/api/v1/books/{id}/analyze`、`/metadata/refresh` | 重新分析所在压缩包 / 刷新该章节 ComicInfo 元数据，`202`（管理员） |
| `GET` | `/api/v1/books/{id}/pages` | 页面列表（`number/fileName/mediaType/width/height/sizeBytes`） |
| `GET` | `/api/v1/books/{id}/manifest`、`/manifest/divina` | Readium WebPub/DiViNa 清单（`application/divina+json`）：`readingOrder` 为每页链接（`/pages/{n}?contentNegotiation=false`，含宽高）、`toc` 为卷内章节目录（`title` + 指向章节起始页的 `href`，`children` 数组）、`resources` 含封面、`links` 含 self 与下载链接；`/manifest/epub`、`/manifest/pdf` 对压缩包按 Komga 规则返回 `400` |
| `GET` | `/api/v1/books/{id}/chapters` | Nook 扩展：本书由压缩包内子文件夹派生的章节导航（`index/title/path/startPage/pageCount`，1 起始页码）；无内部分章时返回 `[]`（网页阅读器优先读 manifest `toc`，仅在拿不到时兜底） |
| `GET` | `/api/v1/books/{id}/pages/{pageNumber}` | 页面图片（支持 `?zero_based=true`、`ETag`/`If-None-Match` 304、`Content-Disposition`） |
| `GET` | `/api/v1/books/{id}/pages/{pageNumber}/thumbnail` | 单页原图/缩略图（同页面接口） |
| `GET` | `/api/v1/books/{id}/file`、`/file/{fileName}`、`/thumbnail`、`/thumbnails` | 下载原压缩包（支持 `Range`/`206`，供客户端直接解析压缩包结构）/ 封面 JPEG / 封面元数据 |
| `GET/PATCH/DELETE` | `/api/v1/books/{id}/read-progress` | 读取 / 更新（`{page?, completed?}`）/ 删除进度 |

### 书单与集合

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET/POST` | `/api/v1/readlists` | 书单列表（分页、搜索）/ 新建 `{name, summary?, bookIds, ordered?}` |
| `GET/PATCH/DELETE` | `/api/v1/readlists/{id}` | 详情 / 修改（可改 `name/summary/bookIds/ordered`）/ 删除 |
| `GET` | `/api/v1/readlists/{id}/books` | 书单内书籍（按书单顺序） |
| `GET/PUT` | `/api/v1/readlists/{id}/read-progress/tachiyomi` | 书单 Tachiyomi 进度（`lastBookRead`、`lastReadContinuousIndex`） |
| `GET/POST` | `/api/v1/collections` | 集合列表 / 新建 |
| `GET/PATCH/DELETE` | `/api/v1/collections/{id}` | 详情 / 修改 / 删除 |
| `GET` | `/api/v1/collections/{id}/series` | 集合内系列 |

### OPDS 1.2

| 路径 | 说明 |
| --- | --- |
| `/opds/v1.2/catalog` | 导航馈送：继续阅读、全部系列、资料库、书单、搜索 |
| `/opds/v1.2/search` | OpenSearch 描述 |
| `/opds/v1.2/series`（含 `?search=`，分页 50） | 系列列表 |
| `/opds/v1.2/series/latest` | 最新系列 |
| `/opds/v1.2/series/{id}` | 系列详情（书籍条目带 PSE 分页流） |
| `/opds/v1.2/libraries`、`/libraries/{id}` | 资料库 |
| `/opds/v1.2/books/latest` | 最新书籍 |
| `/opds/v1.2/books/{id}` | 单本 OPDS 入口（含原文件 acquisition 链接，供第三方客户端发现原文件） |
| `/opds/v1.2/books/{id}/pages/{page}` | 页面图片流（PSE） |
| `/opds/v1.2/keep-reading` | 继续阅读 |
| `/opds/v1.2/readlists`、`/readlists/{id}` | 书单 |

### Web UI

`GET /` 返回内置单页应用（无构建步骤、无外部 CDN，离线可用）：登录页、首页（继续阅读 + 各资料库最近更新）、全部系列（搜索/筛选/排序）、系列详情（书籍目录）、阅读器、书单、集合入口、管理后台（资料库、用户、扫描）、账号面板（改密、API 密钥）。图标与样式全部内嵌。

- **封面显示大小自定义（所有登录用户）**：顶栏右侧「封面大小」按钮可实时调整网格中封面卡片的最小宽度（约 110–280px，预设小 128 / 中 162 / 大 220），范围滑块可任意拖动；这是**每个用户自己的浏览器偏好**，保存在 `localStorage`（键 `nook_cover_size`），不需要管理员权限，也不会影响其他用户。
- 管理员在 **管理 → 资料库** 中点击「添加资料库」/「浏览…」即可在服务器目录树中选择漫画根目录；不会默认把 `comics` 或任何目录建为资料库。
- 列表请求使用单页查询、按系列只加载本系列数据、索引优化与 gzip 压缩；扫描有并发、缩略图按书独立缓存并限制并行解码，内存占用更稳定（默认 128 MiB 软上限）。

---

## 常见问题

**扫不到漫画 / 看不到资料库？**
程序不会自动把任何目录（包括 `/comics`）当成资料库。用管理员登录网页 → **管理 → 资料库 → 添加资料库** → 点「浏览…」选择存放压缩包的目录（Docker 里就是挂载进来的 `/comics` 或其子目录）→ 保存后点「扫描」。确认压缩包在所选 root 之下、扩展名是 `.cbz/.zip/.cbr/.rar`，且不在以 `.` 开头的隐藏目录里；之后可点"扫描"（或在启动时设置 `SCAN_ON_STARTUP=true`，或配置 `SCAN_INTERVAL_MINUTES`）。部分被忽略的文件（`Thumbs.db`、`__MACOSX` 等）属正常。

**为什么压缩包里的子文件夹没有变成单独的章节/封面？**
这是有意与 Komga 对齐的行为（类似 EPUB 整本书一个文件）：**每个压缩包就是 1 本书（1 卷）**，在资料库/系列列表和第三方 Komga 客户端里都只占 1 个封面；内部所有子文件夹里的图片只是这本书的页面，按完整路径自然排序。子文件夹不会生成额外的书或封面，也不会出现一个压缩包变成一堆封面、或者不同系列混在一起的情况。
不过 Komga 的 EPUB 之所以能在"一本书"里选章节，是因为 EPUB 自带目录（TOC）并通过 WebPub manifest 的 `toc` 暴露给阅读器；Nook 把同样的机制用在了压缩包上：`GET /api/v1/books/{id}/manifest` 返回的 `toc` 列出本卷章节及起始页，**Nook 网页阅读器**（手机浏览器也行）直接读取它，在目录抽屉里列出「本卷章节」，点击跳到对应章节的起始页，顶栏显示当前章节名；支持 WebPub manifest 的阅读器也能读到这份目录。

第三方漫画客户端（Mihon / Panels 等）只消费 Komga 的系列/书籍/页面接口、不会请求 manifest 的 `toc`，因此它们只显示整卷连续阅读（这类客户端对 Komga 的 EPUB TOC 同样不显示；悠长漫影把系列里的每个 book 当作一个章节，所以它能看到的是"卷"，看不到压缩包内部的子文件夹章节——另有下面的例外）。在手机浏览器打开 Nook 网页版即可像 Komga 的 EPUB 阅读器一样选卷内章节。

**例外：悠长漫影这类支持"原文件阅读"的客户端可以显示卷内子目录。** 它在 Komga 源下会先尝试通过 `GET /api/v1/books/{id}` 的 `fileName`/`url`、`/api/v1/books/{id}/file`（含 `/file/{fileName}`）、`/download` 以及 OPDS 单本入口获取原始压缩包（需要服务端支持 `Range`）；拿到 CBZ 后走自己的本地 ZIP 引擎，压缩包内的子文件夹就会像本地打开文件一样出现在目录抽屉的「子目录」页签里（与截图中的本地文件行为一致）。只有原文件链失败时它才回落逐页 API，此时不再有子目录。Nook 已补齐这条链路（`fileName`、Komga 风格 `url`、带 `Range` 的 `/file` 与 `/file/{fileName}`、`/opds/v1.2/books/{id}`）；排查时可在服务日志里看是否有 `GET /api/v1/books/{id}/file` 返回 `200`/`206`，若没有则说明客户端没走原文件——可尝试在客户端里重新添加/刷新该 Komga 书源。如果希望在第三方 App 里按话切换并拥有每话独立进度，另一种办法是把每一话分别打包为单独的 `.cbz` 放在同一个系列文件夹下。书与系列的分组规则见上文「[扫描与分组规则](#扫描与分组规则)」。中文路径与 GBK 编码的 ZIP 文件名会自动处理；若压缩包本身损坏（warnings 会给出提示），请重新打包。

**CBR 打不开 / 很慢？**
CBR 由纯 Go 解码器读取。非固实 RAR 通常很快；固实（solid）RAR 每次翻页会重新解码，建议解压后重新压成 `.cbz`（ZIP）以获得最佳体验。

**网页上图片裂开 / 某些页 400？**
不支持的图片扩展名会被跳过，扫描结果里 `Warnings` 会提示；另外页号超出范围会返回 400，越界阅读请回到目录重新打开。

**手机连接失败？**
- 先用手机浏览器打开 `http://服务器IP:25600/api/v1/health`，应返回 `{"status":"UP"}`；打不开说明是网络/防火墙/端口映射问题；
- 地址不要带末尾 `/`，也不要带 `/api`；
- 确认账号是普通用户或管理员（都可以登录），密码正确；如果忘了密码，管理员可在网页"管理 → 用户"重置；若管理员自己忘了密码且没有其他管理员，只能删除 `data/nook.db` 重新初始化（会丢失进度与账号）；
- 在浏览器里能打开、仅 Mihon 报 401：检查是否把邮箱填成了用户名，或密码里包含空格。

**非管理员看不到资料库的 root？**
这是有意的：`/api/v1/libraries` 列表对非管理员隐藏 `root` 字段，与 Komga 行为一致。

**服务重启后登录失效？**
会话保存在 SQLite 中（30 天有效），正常重启不会掉登录；清空 `data/` 或手动退出登录才会失效。每 10 分钟会清理过期会话。

**怎么升级？**
重新 `docker compose up -d --build` 即可，`data/` 与 `comics/` 都是挂载卷，数据不受影响。

---

## GitHub Actions 手动构建（GHCR）

仓库已内置 `.github/workflows/docker-publish.yml`，它**只在手动触发时运行**（`workflow_dispatch`），push 代码、开 PR 都不会自动执行。工作流做三件事：

1. `Vet and test`：`go vet ./...` + `go test ./...`；
2. `Build and push image`：用 Buildx 构建 `linux/amd64` / `linux/arm64` 镜像（纯 Go 静态二进制，arm64 通过 QEMU 构建）；
3. 推送到 GitHub Container Registry（`ghcr.io`），并写入 OCI 标签（标题、描述、源码仓库地址）。

### 推送到 GitHub 后如何触发

1. 先在本地把仓库推送到 GitHub（工作流文件必须在**默认分支**上，Actions 页面才会出现 Run workflow 按钮）；
2. 打开仓库页面 → **Actions** → 左侧选择 **Build and Push Docker Image** → 右上角 **Run workflow**；
3. 填写参数后点绿色 **Run workflow**：

   | 参数 | 默认值 | 说明 |
   | --- | --- | --- |
   | `tag` | `latest` | 要推送的镜像标签；发版可填 `v0.1.0`，之后可再用别的 tag 手动跑一次 |
   | `platforms` | `linux/amd64,linux/arm64` | 构建的目标平台（逗号分隔）；只要 x86 就改成 `linux/amd64` |
   | `push` | 勾选 | 勾选 = 推送到 GHCR；取消勾选只验证能否构建成功，不推送任何东西 |

4. 等两个 job 变绿，在本次运行的 Summary 里可以看到最终镜像名与标签（除 `tag` 外每次还会额外打一个 `sha-<短提交号>` 标签）。
5. 也可以用命令行触发（需安装并登录 `gh`）：
   ```bash
   gh workflow run docker-publish.yml -f tag=latest -f platforms=linux/amd64,linux/arm64 -f push=true
   gh run list --workflow=docker-publish.yml
   ```
6. 该工作流没有 `push` / `pull_request` 等自动触发器，因此永远不会自动运行；想临时停用也可以在 Actions 页面右上角 `...` → **Disable workflow**。

### 拉取与使用 GHCR 镜像

镜像名固定为 `ghcr.io/<owner>/<repo>`，`owner` 和 `repo` 会由工作流自动转成小写（GHCR 要求），例如 GitHub 用户名 `Alice`、仓库 `Komga` → `ghcr.io/alice/komga`。

```bash
# 公开包：直接拉取
docker pull ghcr.io/alice/komga:latest

# 私有包：先登录（用带 read:packages 权限的 PAT，密码处填 token）
echo <你的PAT> | docker login ghcr.io -u <GitHub用户名> --password-stdin
```

在 `docker-compose.yml` 中把 `build:` 换成 `image:` 即可直接使用云端镜像（其余 `environment` / `volumes` / `ports` 不变）：

```yaml
services:
  nook:
    image: ghcr.io/alice/nook:latest
    restart: unless-stopped
    ports:
      - "25600:25600"
    volumes:
      - ./data:/data
      - ./comics:/comics
```

> **包可见性**：即使仓库是公开的，新推上去的 GHCR 包默认仍是 **Private**。若想匿名 `docker pull`：GitHub → 个人主页（或组织页）→ **Packages** → 点进 `komga` 包 → **Package settings** → Danger Zone → **Change visibility** → Public。
> 若构建日志报 `permission_denied: write_package`，检查组织是否禁止了 package 写入，或仓库 Settings → Actions → General 的 Workflow permissions 设置。

### 上传前检查与推送命令

```bash
# 仓库里只应有源码与配置；data/、comics/、*.db 等已被 .gitignore 忽略
git init
git add .
git commit -m "Initial commit: Nook"
git branch -M main
git remote add origin https://github.com/<你>/<仓库>.git
git push -u origin main
```

- 不要提交 `data/`（数据库、密码文件）和 `comics/`（你的漫画），`.gitignore` 已排除；
- `.dockerignore` 已排除 `.git`、`.github`、`.workbuddy`、`data/`、`comics/` 等，构建上下文不会带上无关文件；
- 工作流文件：`.github/workflows/docker-publish.yml`。

---

## 开发与测试

```bash
# 构建全部
go build ./...

# 静态检查
go vet ./...

# 测试（协议流程、每压缩包=一本书模型、重扫软删除、自然排序等）
go test ./...

# 交叉编译 Linux 静态二进制（Docker 里做的事）
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o nook ./cmd/nook
```

目录结构：

```
.github/workflows/docker-publish.yml  手动触发：测试 → 构建多平台镜像 → 推送 GHCR
cmd/nook/              入口（flag/env 解析、初始化管理员、优雅退出）
internal/archive/      ZIP/CBZ、RAR/CBR 读取，GBK 文件名修复，自然排序与编号解析
internal/comicinfo/    ComicInfo.xml 解析（标题/作者/简介/标签/出版社/语言/发售日/阅读方向）
internal/scanner/      扫描目录、每压缩包=一本书、按直接父目录归系列、并发解析与增量复用/软删除
internal/store/        SQLite（modernc.org/sqlite，纯 Go），事务化扫描/分析落库、字段锁、进度/用户/书单/集合
internal/model/        领域模型与 ID 生成（确定性 base32 ID）
internal/imageutil/    缩略图（2:3 裁切、JPEG）与占位封面生成
internal/api/          Komga REST v1/v2、元数据编辑与维护接口、鉴权中间件、OPDS 1.2、端到端测试
internal/web/          go:embed 的 Web UI（原生 JS/CSS，无构建，含元数据编辑弹窗）
```

主要依赖：`modernc.org/sqlite`、`golang.org/x/crypto`（bcrypt）、`golang.org/x/image`（webp 解码、缩放）、`golang.org/x/text`（GB18030）、`github.com/nwaples/rardecode/v2`（RAR）。

设计说明：书/系列的 ID 由"资料库 + 压缩包相对路径（书的 `chapter_path` 恒为空）"做确定性哈希得到（26 字符 base32 字符串，与 Komga 的 ID 形态一致），因此重扫、移动/恢复文件后 ID 与阅读进度都能保持稳定；扫描器对未变化的压缩包（大小 + mtime 相同）直接复用旧记录，只重新打开变化的压缩包，并以最多 4 个 worker 并发解析。
