<div align="center">

# ☁️ CineAlist

### Official OpenList & Alist V3 Cloud-Drive Plugin for [CineVec](https://github.com/Chillwinner/Cinevec)

**Paste one URL, browse cloud-drive mounts & folders, choose Index-Only or Save-Originals, and stream directly inside CineVec — compiled into a zero-dependency Go binary.**

🌐 **English** · [简体中文](README.zh-CN.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Español](README.es.md)

[![GitHub Stars](https://img.shields.io/github/stars/Chillwinner/CineAlist?style=for-the-badge&logo=github&color=D4A853)](https://github.com/Chillwinner/CineAlist/stargazers)
[![Release Build](https://img.shields.io/github/actions/workflow/status/Chillwinner/CineAlist/release.yml?style=for-the-badge&logo=githubactions&logoColor=white&label=Release%20Build)](https://github.com/Chillwinner/CineAlist/actions)
[![Latest Release](https://img.shields.io/github/v/release/Chillwinner/CineAlist?style=for-the-badge&color=D4A853)](https://github.com/Chillwinner/CineAlist/releases/latest)
[![Go 1.27](https://img.shields.io/badge/Go-1.27%20Zero%20Deps-00ADD8?style=for-the-badge&logo=go&logoColor=white)](https://go.dev/)
[![Platforms](https://img.shields.io/badge/Platforms-Win%20%7C%20Linux%20%7C%20macOS-111111?style=for-the-badge)](https://github.com/Chillwinner/CineAlist/releases/latest)
[![License](https://img.shields.io/badge/License-MIT-2ea44f?style=for-the-badge)](LICENSE)

</div>

---

## ✨ Key Features

- **Compatible with Both OpenList & Alist V3**: Automatically detects `openlist` vs `alist`, supports guest access, username/password JWT login (with auto re-login on 401), and access token auth.
- **1-Box Smart URL Connect**: Paste any browser URL (e.g. `http://192.168.1.10:5244/115/Movies`) — CineAlist splits the server origin and initial folder automatically.
- **Sidebar Mounts, Shortcuts & Recursive Scan**: Browse top-level mounts, pin favorite folders, toggle **By Folder** / **By Month** grouping, or run **Scan All** to recursively list media across subfolders.
- **Dual Storage Mode (`Index Only` vs `Save Originals`)**: Keep only lightweight covers, keyframes, and remote locators (default), or download full originals into CineVec storage for offline playback.
- **Smart Thumbnail Proxy & Cache**: Falls back to Alist `/p/` proxy with local downscaled JPEG caching when drivers (such as Quark) omit `thumb`, preventing browser main-thread lag.
- **Live `/p/` Playback Resolver & 4-Stage Transfer Deck**: Resolves `/p/` proxy links on demand with a 5-minute cache, auto-tags items with mount & parent folder names, detects sibling `.srt/.vtt/.ass` subtitles, and streams live 4-stage import progress.

---

## 🚀 Installation & Quick Start

> **Prerequisite**: A running [CineVec](https://github.com/Chillwinner/Cinevec) instance (`v1.6+`).

1. Open CineVec → **Settings → Plugin Center & Marketplace**.
2. Paste this registry URL into **Add plugin registry URL** and click **Add Source**:
   ```text
   https://raw.githubusercontent.com/Chillwinner/CineAlist/main/registry.json
   ```
3. Click **Install** on **CineAlist**, then open the **CineAlist** tab in the top bar.
4. Paste your OpenList / Alist URL and connect.

---

## 📝 Changelog

### 2026/12/24 (`v1.0.0`)
- Initial release of **CineAlist** (`v1.0.0`) for CineVec `v1.6+` (`clouddrive` workspace), supporting both **OpenList** and **Alist V3**.
- Added 1-box URL connect, mount sidebar & shortcuts, recursive directory walk, By-Folder / By-Month grouping, `/p/` proxy playback resolver, sibling subtitle detection, `403/429` rate-limit circuit breaker, cached `/p/` image thumbnail downscaling, and live 4-stage import pipeline telemetry.

---

## 🤝 Community & Acknowledgments

[![LINUX DO](https://img.shields.io/badge/Community-LINUX_DO-111827?style=flat-square)](https://linux.do/)

This project endorses and supports the open-source sharing spirit of the [**LINUX DO**](https://linux.do/) community.

<div align="center">

Built for [**CineVec**](https://github.com/Chillwinner/Cinevec) · Supported by [**LINUX DO**](https://linux.do/) · Released under the [MIT License](LICENSE)

</div>
