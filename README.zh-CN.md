<div align="center">

# ☁️ CineAlist

### [CineVec](https://github.com/Chillwinner/Cinevec) 官方 OpenList & Alist V3 网盘接入插件

**一个输入框粘贴网盘地址，支持挂载目录浏览、按文件夹/按月份分组、仅建索引或保存原片，并在 CineVec 放映室直接解析播放——纯 Go 标准库零第三方依赖。**

🌐 [English](README.md) · **简体中文** · [日本語](README.ja.md) · [한국어](README.ko.md) · [Español](README.es.md)

[![GitHub Stars](https://img.shields.io/github/stars/Chillwinner/CineAlist?style=for-the-badge&logo=github&color=D4A853)](https://github.com/Chillwinner/CineAlist/stargazers)
[![Release Build](https://img.shields.io/github/actions/workflow/status/Chillwinner/CineAlist/release.yml?style=for-the-badge&logo=githubactions&logoColor=white&label=Release%20Build)](https://github.com/Chillwinner/CineAlist/actions)
[![Latest Release](https://img.shields.io/github/v/release/Chillwinner/CineAlist?style=for-the-badge&color=D4A853)](https://github.com/Chillwinner/CineAlist/releases/latest)
[![Go 1.27](https://img.shields.io/badge/Go-1.27%20零依赖-00ADD8?style=for-the-badge&logo=go&logoColor=white)](https://go.dev/)
[![Platforms](https://img.shields.io/badge/Platforms-Win%20%7C%20Linux%20%7C%20macOS-111111?style=for-the-badge)](https://github.com/Chillwinner/CineAlist/releases/latest)
[![License](https://img.shields.io/badge/License-MIT-2ea44f?style=for-the-badge)](LICENSE)

</div>

---

## ✨ 核心特性

- **同时兼容 OpenList 与 Alist V3**：自动识别服务端类型，支持免密访客、账号密码 JWT 登录（401 自动续期）以及 Token 认证。
- **单框智能拆分连接**：直接粘贴浏览器打开的目录链接（如 `http://192.168.1.10:5244/115/电影`），自动拆分地址与初始路径。
- **网盘挂载导航、收藏与递归扫描**：左侧自动列出顶层挂载与快捷收藏，支持 **按文件夹 / 按月份** 分组与 **扫描子目录**。
- **双保存模式（仅建索引 / 保存原片到本地）**：默认「仅建索引（省空间）」，只保留封面、关键帧向量与来源链接；也可一键切换保存原片。
- **代理缩略图缩放缓存**：当夸克等驱动不返回 `thumb` 时，图片自动回退至 `/p/` 代理并压缩缓存为轻量 JPEG，避免大图卡顿。
- **站内 `/p/` 直播解析与 4 阶段传输台**：支持 5 分钟 TTL 链接缓存、自动打标挂载名与父目录、同名字幕检测、403/429 自动熔断保护，以及 4 阶段实时导入流水线。

---

## 🚀 安装与快速上手

> **前置条件**：已运行 [CineVec](https://github.com/Chillwinner/Cinevec)（`v1.6+`）。

1. 打开 CineVec → **设置 → 插件中心与市场**。
2. 在 **添加插件仓库源** 中填入：
   ```text
   https://raw.githubusercontent.com/Chillwinner/CineAlist/main/registry.json
   ```
3. 点击 **安装 CineAlist**，随后在顶栏进入 **CineAlist** 标签页。
4. 粘贴 OpenList / Alist 网页地址即可连接浏览与导入。

---

## 📝 更新日志

### 2026/12/24（`v1.0.0`）
- 首次发布 **CineAlist `v1.0.0`**（适配 CineVec `v1.6+` 的 `clouddrive` 工作区），同时兼容 **OpenList** 与 **Alist V3**。
- 支持单框连接、左侧挂载导航与快捷收藏、递归扫描子目录、按文件夹/按月份分组、`/p/` 代理播放解析、同名字幕识别、403/429 限流保护、代理缩略图缩放缓存，以及 4 阶段实时导入流水线。

---

## 🤝 社区与致谢

[![LINUX DO](https://img.shields.io/badge/Community-LINUX_DO-111827?style=flat-square)](https://linux.do/)

本项目认可并支持 [**LINUX DO**](https://linux.do/) 社区的开源分享精神，感谢 [LINUX DO 社区](https://linux.do/) 提供技术交流与开源展示平台。

<div align="center">

专为 [**CineVec**](https://github.com/Chillwinner/Cinevec) 打造 · 认可并支持 [**LINUX DO**](https://linux.do/) · 基于 [MIT License](LICENSE) 开源

</div>
