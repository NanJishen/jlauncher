# 极限启动器

基于 [MyGo](https://mygo.run)（原生 UI）开发的 Windows 应用启动器：常驻托盘、内存占用低，
用全局热键、托盘或双击桌面唤出，点一下图标就启动软件。

## 特性

- **分类 + 图标网格 + 二级菜单**：分类可用 SVG 图标，也可以整个隐藏分类栏，用滚轮切换
- **全键盘操作**：方向键移动选择、`Enter` 启动、`Alt+Enter` 打开所在目录；
  启动项还能设置程序内快捷键（单个字符或 `F1`–`F24`）
- **即时搜索**：`Ctrl+F` 或 `/`，跨所有分类和子菜单
- **Everything 接力**：配置 `everything` 开启后，搜索没有本地匹配时按回车，把搜索词交给本机常驻的 Everything 1.5 弹出结果窗口
- **三种唤出方式**：全局热键、双击托盘图标、双击桌面空白处（启动器出现在鼠标位置）
- **点击别处自动收回**
- **图标磁盘缓存**：重启后图标第一帧就显示，软件升级换了图标会自动更新
- **低占用**：面板常驻隐藏，只创建一次；全局鼠标钩子按需安装；启动后和每次隐藏后主动回收内存
- **配置友好**：支持 `%USERPROFILE%` 等环境变量，路径里可以直接写 Windows 的 `\`

本程序只支持 Windows。

## 首次使用

1. **先初始化 MyGo 项目**（会生成 `go.mod`、`mygo.json` 等骨架文件）：

   ```powershell
   go run github.com/egoist/mygo/cmd/mygo@latest init
   ```

   按提示选择原生 UI（native）模板；也可以直接写成 `init -template native launcher`。
2. 把本仓库的文件复制进去，覆盖同名文件（尤其是 `main.go`、`mygo.json`、`resources/icon.png`），
   并**删除骨架自带的 `main_test.go`**：它测试的是骨架的示例界面，引用的 `app` 类型在覆盖后的 `main.go` 里不存在，
   不删的话 `go vet` / `go test` 会报 `undefined: app`。
3. 仓库里不包含个人配置：把 `config.example.json` 复制为 `config.json`，再按自己的软件路径修改。
4. 按下面的“构建”运行或打包。

## 构建

```powershell
go tool mygo dev                          # 开发运行
go tool mygo build                        # 打包（含 setup 安装程序）
go tool mygo build -skip-installer        # 只生成 exe，不生成安装程序
```

产物在 `build/windows-amd64/`，可执行文件名为 `jlauncher.exe`（`mygo.json` 的 `name`；
Windows 上显示的名字是“极限启动器”，由 `windows.displayName` 设置）。

程序默认读取与 exe 同目录的 `config.json`，也可以用 `-config <路径>` 指定；`-ontop` 让窗口始终置顶。
首次运行时 exe 旁边没有 `config.json` 会自动生成一份默认配置（内容同 `config.example.json`）。安装包不带 `config.json`，升级安装不会覆盖你自己的配置。
不要把个人 `config.json` 放进 `resources/` 再发布：它会被打进安装包，每次升级都覆盖用户的配置（`/resources/config.json` 已在 `.gitignore` 里）。

## 使用

| 操作 | 说明 |
|---|---|
| 全局热键（默认 `Alt+F12`，可在配置里改） | 显示 / 隐藏启动器 |
| 单击托盘图标 | 显示启动器。右键菜单：显示 / 重启 / 配置（打开配置文件）/ 刷新 / 退出 |
| 双击桌面空白处 | 启动器出现在鼠标的右下方（鼠标在启动器左上角，靠近屏幕边缘时自动挪进屏幕）；双击桌面图标不会触发 |
| 点击启动器以外的地方 | 启动器自动收回 |
| 点击图标 | 启动；带子项的图标弹出子菜单（以该图标为中心，不会超出启动器边缘；背景变暗，子菜单底色与启动器一致） |
| 右键图标 | 启动 / 定位（打开所在目录）/ 新建（子菜单：程序、目录、菜单、分类；添加到该条目右侧，分类加在当前分类右边）/ 移动（子菜单：上移、下移、左移、右移，与相邻条目交换位置，到头的方向置灰）/ 配置（子菜单：重命名、改图标、设参数、快捷键）/ 删除（确认后删除）。所有修改都会自动写回 `config.json`。菜单画在启动器窗口内，配色与启动器一致 |
| 右键空分类 / 空菜单的空白处 | 新建（程序、目录、菜单、分类） |
| 点击分类标签、滚轮、`Tab` / `Shift+Tab` | 切换分类（`Tab` 下一个，`Shift+Tab` 上一个，首尾循环；搜索中按下会同时结束搜索） |
| `←` `↑` `↓` `→` | 移动选择（聚焦的启动项文字变橙色，并有很淡的底色）；有子项的图标按 `Enter` 展开后，再用方向键选择子项 |
| `Enter` | 启动选中项 |
| `Alt+Enter` / `Alt`+鼠标左键 | 打开选中项 / 被点击项所在的目录（对网格、子菜单、搜索结果都有效） |
| 启动项的快捷键 | 启动器显示时，直接按下条目配置的字符（或 `F1`–`F24`）就启动它，见“程序内快捷键” |
| `Ctrl+F` | 显示搜索框并开始搜索（平时隐藏）。`↑` `↓` 选择结果，`Enter` 启动，`Alt+Enter` 打开所在目录 |
| `/` | 同 `Ctrl+F`：显示搜索框并开始搜索（`/` 没有被启动项占用为快捷键时） |
| `Esc` | 依次：清空搜索词、收起子菜单、收起搜索框，最后才隐藏启动器 |

每次呼出都从首页（第一个分类）开始，默认显示在鼠标所在显示器的正中央。
启动应用后启动器自动隐藏。

## 配置

### config.json

下面是带注释的示例（实际的 JSON 文件里不能写注释）：

```jsonc
{
  "window": {
    "columns": 7,                // 网格列数
    "rows": 4,                   // 网格最少显示行数；分类项目更多时窗口自动增高
    "hotkey": "Alt+F12",         // 全局热键；省略时默认 Alt+F12
    "trayIcon": "C:/x/app.ico",  // 可选；不写则使用内置的 resources/icon.png
    "autoHide": true,            // 点击其他地方时自动收回；不写默认 true
    "desktopDoubleClick": true,  // 双击桌面空白处呼出；不写默认 true
    "iconCache": true,           // 图标磁盘缓存；不写默认 true
    "showCategories": true,      // 显示顶部分类栏；不写默认 true，false 则完全隐藏
    "independentLaunch": true    // 启动的软件作为独立进程（不显示为启动器的子进程）；不写默认 true
  },
  "everything": false,           // 搜索无本地匹配时回车调用 Everything 搜索；不写默认 false
  "everythingPath": "",          // 可选：Everything.exe 路径，自动查找失败时用它（支持 %环境变量%）
  "categories": [
    {
      "name": "首页",
      "icon": "<svg …>…</svg>",  // 可选：SVG 源码，见“分类图标”
      "items": [
        { "name": "MPV", "path": "%USERPROFILE%/scoop/apps/mpv-git/current/mpv.exe", "type": "app", "key": "m" },
        { "name": "Player", "type": "menu", "icon": "C:/x/player.ico", "items": [ /* 子项 */ ] }
      ]
    }
  ]
}
```

- `window.rows` 是网格内容区的**最少行数**，默认 `4`。窗口会按所有分类中项目最多的那一类自动计算所需行数：如果项目不足 `rows × columns`，仍保留配置的最少行数；如果项目超出，则自动增高窗口以完整显示，不会裁切项目。
- `window.hotkey` 是全局唤出 / 隐藏热键，默认 `Alt+F12`；配置留空或省略时也使用这个默认值。
- 条目字段：`name`（必填）、`path`、`args`、`icon`、`type`（`app` / `folder` / `menu`）、`key`（程序内快捷键）、`items`。`type` 为 `menu` 时即使还没有 `items` 也是（空）菜单，点开后在里面右键新建子项。
  `path`、`args`、`icon` 没有就省略；有 `items` 的条目就是子菜单。
- 路径可以用 `/`，也可以直接写 Windows 的 `\`，支持 `shell:AppsFolder\…`、`shell:MyComputerFolder` 和网络路径
  （`//服务器/共享` 或 `\\服务器\共享`）。下面两种写法效果相同：

  ```
  "path": "C:\Program Files\App\app.exe"
  "path": "C:\\Program Files\\App\\app.exe"
  ```

  读取配置时，字符串里除 `\\`、`\"`、`\uXXXX` 以外的反斜杠都按普通字符处理，所以 `C:\temp\new`
  不会被当成制表符和换行；路径以反斜杠结尾（`"D:\Games\"`）也可以。`args` 里的引号仍然要写成 `\"`。
- 支持环境变量 `%USERPROFILE%`、`%APPDATA%`、`%LOCALAPPDATA%` 等，可用在 `path`、`args`、`icon`、`trayIcon`；
  变量不存在时原样保留。
- 条目的图标优先取 `icon` 字段（`.ico` 或可执行文件），否则取目标文件自身的系统图标，都取不到时显示名称的首字符。
- `everything`：调用 Everything 搜索的开关。开启后搜索没有本地匹配时，按回车把搜索词交给本机常驻的
  Everything（自动查找它的 exe：配置路径 → 正在运行的进程 → 常见安装目录，都找不到时用 `everythingPath` 指定）。
- 开关类设置的值要写成 `true` / `false`（不加引号）。写错的设置项会被忽略。

### 程序内快捷键

给启动项加 `key` 字段，启动器显示后直接按下这个字符就启动该项：

```json
{ "name": "Chrome", "path": "…/chrome.exe", "type": "app", "key": "c" }
```

- `key` 可以是**单个字符**（字母、数字、符号都行），也可以是**功能键 `F1`–`F24`**，不区分大小写；其他写法会被忽略。
- 对所有分类和子菜单里的启动项都有效，不论当前显示哪个分类；带子项的启动项按下后会切到它所在的分类并展开子菜单。
- 同一个字符被多个启动项使用时，只保留配置里靠前的那个。
- 按 `Ctrl+F` 打开搜索框后，字符用于输入搜索词，不会触发快捷键；收起搜索框后恢复。
- 输入法处于中文状态时，字母键会被输入法接管，请切到英文输入；数字和多数符号一般不受影响。

### 分类图标

分类可以写 `icon` 字段（SVG 源码）。有图标的分类，标签上只显示图标；没有或解析失败时显示分类名。
图标用 `currentColor` 着色，会自动跟随标签的状态（当前分类为橙色，其余为灰色，悬停时变亮）。

建议 `viewBox="0 0 24 24"`、描边风格（`stroke`），只使用 `<path>` 和 `<circle>`；
路径里用 `M` `L` `C` `Z` 就够了，圆弧请先转成贝塞尔曲线。JSON 里的引号要写成 `\"`。

下面的 `…` 是外层的 `<svg>` 标签（所有分类都一样）：

```
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor"
     stroke-width="2" stroke-linecap="round" stroke-linejoin="round">…</svg>
```

| 分类 | 内容 |
|---|---|
| 首页 | `<path d="M3 11L12 3L21 11V20H15V14H9V20H3Z"/>` |
| 软件（应用网格） | `<path d="M4 4H10V10H4ZM14 4H20V10H14ZM14 14H20V20H14ZM4 14H10V20H4Z"/>` |
| 游戏 | `<path d="M7 6H17L21 10L22 16L20 19L16 16H8L4 19L2 16L3 10Z"/><path d="M7 10V13M5.5 11.5H8.5"/><circle cx="15.5" cy="11" r="1"/><circle cx="18" cy="13" r="1"/>` |
| 工具（扳手，来自 [Lucide](https://lucide.dev)，ISC 许可） | `<path d="M14.7 6.3 C14.32 6.69 14.32 7.31 14.7 7.7 L16.3 9.3 C16.69 9.68 17.31 9.68 17.7 9.3 L21.47 5.53 C22.5 7.81 22.01 10.48 20.25 12.25 C18.48 14.01 15.81 14.5 13.53 13.47 L6.62 20.38 C5.79 21.21 4.45 21.21 3.62 20.38 C2.79 19.55 2.79 18.21 3.62 17.38 L10.53 10.47 C9.5 8.19 9.99 5.52 11.75 3.75 C13.52 1.99 16.19 1.5 18.47 2.53 L14.71 6.29 Z"/>` |

隐藏分类栏（`"showCategories": false`）后窗口会相应变矮，用滚轮切换分类；
这时 `Ctrl+F` 的搜索框会浮在内容区顶部（带阴影，盖住网格最上面一部分），输入搜索词后结果列表从搜索框下方开始。

## 独立进程

任务管理器按“创建者”把进程归在一起：如果由启动器直接启动软件，软件就会显示成启动器的子进程
（浏览器这类多进程软件一整串都会挂在启动器下面）。所以默认由一个很快就退出的中间进程去启动软件
（启动器运行自己 `jlauncher --spawn …`，启动软件后立即退出），软件会作为独立的顶层进程出现。
`window.independentLaunch` 设为 `false` 可以关闭，改为直接启动。

## 图标缓存

提取过的软件图标以 PNG 存到用户缓存目录（`%LOCALAPPDATA%\jlauncher\icons`），之后启动直接读取：

- 命中缓存时，第一次绘制就同步读取，第一帧就是图标；
- 不调用系统图标接口，也不访问网络盘；
- 启动 5 秒后在后台比对源文件（exe / ico）的修改时间和大小，软件升级换了图标会自动更新；
  目录、`shell:AppsFolder`（UWP）、网络盘离线时拿不到文件信息，沿用缓存；
- 配置里已经没有的图标，其缓存会被清理；缓存按图标像素尺寸区分，显示缩放变了会重新生成；
- 想强制全部重新提取：托盘右键“刷新”，或删除上述目录。

## 低占用的做法

- 面板只创建一次并隐藏常驻（`Panel` + `Hidden`）；纯色窗口，不用透明和动画；只构建当前分类的界面；图标按需加载并缓存。
- 全局鼠标钩子（双击桌面呼出、点击外部收回）**不是常驻的**：只在“桌面处于前台”或“启动器显示”时才安装，
  其余时间完全卸载，鼠标移动不会触发任何代码。前台窗口的变化用 `SetWinEventHook` 监听，只在切换窗口时回调。
- 是否显示由程序自己维护的状态判断，窗口失焦事件据此去重，避免“隐藏→失焦→隐藏”的循环。
- 启动后（1 / 3 / 8 秒）和每次隐藏后（0.8 / 3 秒）回收 Go 堆并收缩工作集。

## 项目文件

```
mygo.json            应用名称、版本、标识符
config.example.json  示例配置（复制为 config.json 使用）
resources/icon.png   程序图标（exe、托盘）

main.go              入口：命令行参数、应用生命周期、创建窗口
window.go            显示 / 隐藏、托盘、全局热键、启动条目
view.go              界面：分类栏、图标网格、搜索框、搜索结果、子菜单
style.go             尺寸与配色
keys.go              键盘：方向键、回车、程序内快捷键
search.go            搜索
config.go            读取配置（环境变量、Windows 路径写法）
icons.go             图标加载（.ico 解码、系统文件图标）与按需缓存
iconcache.go         图标磁盘缓存
launch.go            启动条目、打开所在目录
launch_windows.go    ShellExecute 启动（含独立进程的中间进程）、内存回收、双击间隔
everything_windows.go 查找并调用 Everything 搜索
window_windows.go    去掉系统给窗口画的边框
desktop_windows.go   全局鼠标钩子：双击桌面呼出、点击外部收回
```


### Everything 1.5 搜索接力

在 `config.json` 中设置：

```json
"everything": true,
"everythingPath": "D:/Qsync/Apps/Everything/Everything.exe"
```

`everythingPath` 应指向实际的 `Everything.exe`。留空时启动器会尝试自动查找。搜索接力使用 Everything 1.5 的 `-search*` 命令行参数，将完整搜索词交给 Everything；此调用方式面向 Everything 1.5，不适用于旧版 1.4。

## 发布

推送版本标签后，GitHub Actions（`.github/workflows/release.yml`）会在 Windows 上构建安装包并发布到 Releases：

1. 改 `mygo.json` 的 `version`，在 `CHANGELOG.md` 里写好对应的 `## x.y.z` 小节（发布说明取自这一节）。
2. 提交并推送，然后打标签：`git tag v1.1.0 && git push origin v1.1.0`。标签必须是 `v` + `mygo.json` 的版本，否则构建会报错停下。
3. 几分钟后，Releases 里出现 `jlauncher-setup-1.1.0-amd64.exe`。标签里带 `-`（如 `v1.2.0-beta.1`）会标为预发布。
