<div align="center">

# ☁️ CineAlist

### [CineVec](https://github.com/Chillwinner/Cinevec) 公式 OpenList & Alist V3 クラウドドライブ連携プラグイン

**URL を貼るだけでマウント済みクラウドをブラウズし、インデックス専用／原本保存を選択して CineVec で直接再生できるゼロ依存 Go バイナリ。**

🌐 [English](README.md) · [简体中文](README.zh-CN.md) · **日本語** · [한국어](README.ko.md) · [Español](README.es.md)

[![Latest Release](https://img.shields.io/github/v/release/Chillwinner/CineAlist?style=for-the-badge&color=D4A853)](https://github.com/Chillwinner/CineAlist/releases/latest)
[![License](https://img.shields.io/badge/License-MIT-2ea44f?style=for-the-badge)](LICENSE)

</div>

---

## ✨ 主な機能

- **OpenList & Alist V3 両対応**: ゲストアクセス、ID/パスワード JWT ログイン（401 自動再認証）、Token 認証を自動判別。
- **1ボックス接続 & サブフォルダ再帰スキャン**: URL と初期パスを自動分割し、フォルダ別／月別グルーピングとクイックお気に入りに対応。
- **省スペース索引モード / 原本保存**: デフォルトは軽量インデックスのみ保存。必要に応じて原本のローカル保存にも切り替え可能。
- **プロキシサムネイル縮小キャッシュ & 4段階転送パイプライン**: `thumb` 未返却のドライブでも `/p/` 経由で軽量 JPEG キャッシュを生成し、インポート進捗をリアルタイム表示します。

## 🚀 クイックインストール (`CineVec v1.6+`)

**設定 → プラグインセンター** に以下のレジストリ URL を追加してください：

```text
https://raw.githubusercontent.com/Chillwinner/CineAlist/main/registry.json
```

## 📝 更新履歴

### 2026/12/24 (`v1.0.0`)
- OpenList・Alist V3 対応の **CineAlist `v1.0.0`** を初公開。再帰スキャン、フォルダ／月別表示、`/p/` 再生リゾルバ、サムネイル縮小キャッシュ、4段階リアルタイムインポートパイプラインを搭載。

---

[![LINUX DO](https://img.shields.io/badge/Community-LINUX_DO-111827?style=flat-square)](https://linux.do/) · Released under the [MIT License](LICENSE)
