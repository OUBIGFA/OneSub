# Lobe MyGo 原生组件集成

上游：[lobehub/lobe-mygo](https://github.com/lobehub/lobe-mygo)，MIT。
2027-01-01 核查主分支并锁定修订 `2efac322abfd2044de7ce12956b19079e9ec0390`。
模块版本、源码 ZIP、原文件与许可证 SHA-256 见
[清单](../../manifests/lobe-mygo.json)。

工作台用 MyGo 1.0 原生接口构建表单、选择器、分段控件、页签、对话框和菜单。图标取自 Lobe MyGo 的 Lucide 包。

`native-integration.patch` 将主题、阴影和本地化接入固定的 MyGo 版本。补丁中的 `pkg/native/action` 基于 `ui.ButtonBase` 提供按钮和图标按钮，`pkg/native/motion` 提供缓动曲线。组件跟随应用的明暗主题、字号和蓝色强调色。

`tools/prepare_mygo.py` 核对上游文件和许可的 SHA-256，再将补丁应用到本地副本。源码或补丁变化时重新准备副本，模块缓存保持原样。

离屏回归使用应用的实际页面，覆盖菜单、模型输入、双语布局、文字缩放、明暗主题和首帧稳定性。
