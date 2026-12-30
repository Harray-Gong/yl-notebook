# YL 笔记

桌面笔记工具，笔记就是普通的 Markdown 文件，与 [Obsidian](https://obsidian.md) 格式相同。Go + [Wails](https://wails.io) + Vue 3，图标来自 [Lucide](https://lucide.dev)。

## 下载

在 [Releases](https://github.com/Harray-Gong/yl-notebook/releases) 里按电脑选择安装包，每个版本改了什么见[更新记录](CHANGELOG.md)：

| 电脑 | 文件名里有 | 要求 |
|---|---|---|
| Windows 64 位 | `windows-x64-setup.exe` | Windows 10 以上，需要 WebView2（Windows 11 自带，缺少时启动会提示下载） |
| Windows 32 位 | `windows-x86-setup.exe` | 同上 |
| Linux 64 位 | `linux-x64.deb` | Ubuntu 22.04、Debian 12 或更新，用 `sudo apt install ./文件名.deb` 安装 |
| 苹果电脑 | `macos-universal.dmg` | macOS 13 以上，Intel 和 Apple 芯片通用，尚未实际试用 |

## 打包

### 发布新版本（推荐，不需要苹果电脑）

GitHub 会自动打好四个安装包，放到 Releases：

1. 修改 `wails.json` 里的 `productVersion`，例如 `0.2.0`，并在 [CHANGELOG.md](CHANGELOG.md) 写上这个版本解决了什么问题，它会显示在下载页上。
2. 提交后，推送同一个版本号的标签，前面加 `v`：

```bash
git tag v0.2.0
git push origin main v0.2.0
```

只想打包、不发布时，在仓库的 Actions 里手动运行“打包发布”，结果在那次运行的 Artifacts 里，保留 7 天。

### 在自己的电脑上打包

都需要先装 Go 1.26+、Node 20+，再安装 Wails：

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.6
```

结果都在 `build/dist`。

**Windows 64 位、32 位和 Linux**：在 Ubuntu 22.04 上运行，Windows 用户可以用 WSL。一次打好三个包。

```bash
sudo apt install nsis libgtk-3-dev libwebkit2gtk-4.1-dev
bash build/package.sh
```

**苹果**：只能在苹果电脑上打，Intel 和 Apple 芯片都可以。

```bash
xcode-select --install
bash build/package-macos.sh
```

**只要 Windows 程序本身，不要安装包**：在 Windows、Linux、WSL 上都可以，32 位把 `amd64` 换成 `386`。结果在 `build/bin`。

```bash
wails build -platform windows/amd64
```

### 测试

```bash
go test ./internal/...
cd frontend && npm test
```

## 文件格式

默认的笔记文件夹是 `%USERPROFILE%\YL笔记`，也可以直接选择已有的 Obsidian 仓库，两边同时使用。

| 内容 | 存放方式 |
|---|---|
| 笔记 | `.md` 文件，文件名就是标题 |
| 文件夹 | 真实的文件夹，由你自己新建，可以多级 |
| 标签、置顶 | 文件开头的属性（`tags`、`pinned`），其他属性原样保留；正文里的 `#标签` 也会识别 |
| 模板 | “模板”文件夹里的普通笔记（遵循 Obsidian 的模板文件夹设置），支持 `{{title}}`、`{{date}}`、`{{date:YYYY年M月D日}}`、`{{time}}`，以及本周的 `{{monday}}`、`{{friday}}`。后两个是本应用特有的 |
| 附件 | 原文件，用 `![[文件名]]` 引用；位置遵循 Obsidian 的附件设置，没有设置时放在 `attachments/` |
| 回收站 | `.trash/`，30 天后自动清理 |

索引、历史版本、同步进度和云盘授权放在 `%APPDATA%\YLNotebook`，不会写进笔记文件夹。云盘授权由 Windows 加密保存，其他系统依靠文件权限。

**本机和云盘上的内容都没有加密。** 能使用这台电脑的人、云盘服务商、能登录你云盘账号的人都可以阅读。

## 云盘同步

云端是笔记文件夹的镜像，目录和文件完全相同，可以在云盘里直接打开、修改或新增文件。

电脑上已登录 OneDrive 时，启动后默认连上它；主动断开后不会再自动连接。可以同时连接多个云盘，连接、断开或某一个出错都不影响其他的，每次同步后各处内容一致。

- 自动同步：按“设置 → 通用”里的间隔进行，从上次同步算起，默认 10 分钟；也可以关闭。不会一改动就上传。
- 手动同步：点左下角的同步按钮，选“同步到云盘”。
- 从云盘恢复：在同一个菜单里，放弃还没同步的修改。会先列出不一致的文件，可以只选其中几个。换掉的笔记留在历史版本，附件和本机多出的文件进回收站。改动一旦同步上去，云盘里就是新内容，要退回更早的内容请用“历史版本”。

同步和恢复都只处理有变化的文件，没改过的不会重新上传、下载或覆盖。

使用本机 OneDrive 时，笔记放在 OneDrive 的 `YL笔记` 文件夹，由 OneDrive 客户端上传。

百度网盘用客户端的“同步空间”：开启后在“设置 → 百度网盘”里选择它的目录（名为 `BaiduSyncdisk`，选到上一级也可以）。上传由百度网盘客户端完成，不用注册应用。

阿里云盘用客户端的“自动同步文件夹”：在“设置 → 阿里云盘”里连接一个目录（默认和 OneDrive 用同一个），再在客户端里设成同一个位置。不要让它直接同步正在编辑的笔记文件夹，否则一改动就会上传。它的客户端只上传，在云盘网页上改的内容不会回到电脑；从阿里云盘恢复时，读的是电脑上的这个目录。

笔记始终放在单独的文件夹里，不会散落在云盘根目录。

没有登录 OneDrive 客户端，或要用另一个账号时，可以用自己注册的应用连接：在 <https://entra.microsoft.com/> 注册应用，账户类型选 Any Entra ID Tenant + Personal Microsoft accounts，并开启 Allow public client flows，再填入客户端 ID。笔记放在 `应用/<应用名称>`。

- 两边都改过同一个文件时，两份都会保留，本机的一份另存为“冲突副本”。一边删除、一边修改时保留修改。
- 一次有大量文件从本机或云端消失时会先询问，不会直接删除。
- 不同步：以 `.` 开头的文件和文件夹（包括 `.obsidian`、`.trash`）、空文件夹、超过 50 MB 的文件。
- 网盘没有提供统一的防覆盖写入。两台设备在几秒内同时上传同一个文件时，后上传的会覆盖云端；被覆盖的笔记可以在那台设备的“历史版本”里找回，附件没有历史版本。

## 协议

[MIT](LICENSE)：可以自由检出、使用、修改、二次开发和再发布，也可以商用，保留版权声明和协议文字即可。用到的开源组件遵循各自的协议。

联系作者：<gong86627@qq.com>
