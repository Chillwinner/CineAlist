<div align="center">

# ☁️ CineAlist

### [CineVec](https://github.com/Chillwinner/Cinevec) 공식 OpenList & Alist V3 클라우드 드라이브 플러그인

**URL 하나만 붙여넣어 마운트된 클라우드 폴더를 탐색하고, 인덱스 전용/원본 저장 모드를 선택해 CineVec에서 바로 재생할 수 있는 제로 의존성 Go 바이너리입니다.**

🌐 [English](README.md) · [简体中文](README.zh-CN.md) · [日本語](README.ja.md) · **한국어** · [Español](README.es.md)

[![Latest Release](https://img.shields.io/github/v/release/Chillwinner/CineAlist?style=for-the-badge&color=D4A853)](https://github.com/Chillwinner/CineAlist/releases/latest)
[![License](https://img.shields.io/badge/License-MIT-2ea44f?style=for-the-badge)](LICENSE)

</div>

---

## ✨ 주요 기능

- **OpenList & Alist V3 완벽 호환**: 게스트, 계정/비밀번호 JWT(401 자동 재로그인), 액세스 토큰 인증을 자동 지원합니다.
- **원박스 연결 및 하위 폴더 재귀 스캔**: URL과 경로를 자동 분리하고 폴더별/월별 그룹화 및 즐겨찾기를 제공합니다.
- **공간 절약 인덱스 전용 / 원본 저장**: 기본 인덱스 전용 모드와 오프라인 원본 백업 모드를 자유롭게 전환합니다.
- **프록시 썸네일 축소 캐시 & 4단계 실시간 전송 콘솔**: 썸네일이 비어 있는 드라이브도 `/p/` 경유 경량 JPEG 캐시를 생성하며 가져오기 진행 상황을 실시간 표시합니다.

## 🚀 빠른 설치 (`CineVec v1.6+`)

**설정 → 플러그인 센터**에 아래 레지스트리 URL을 추가하세요:

```text
https://raw.githubusercontent.com/Chillwinner/CineAlist/main/registry.json
```

## 📝 변경 이력

### 2026/12/24 (`v1.0.0`)
- OpenList 및 Alist V3를 지원하는 **CineAlist `v1.0.0`** 최초 릴리스 (재귀 스캔, 폴더/월별 그룹, `/p/` 재생 리졸버, 썸네일 캐시, 4단계 실시간 파이프라인 포함).

---

[![LINUX DO](https://img.shields.io/badge/Community-LINUX_DO-111827?style=flat-square)](https://linux.do/) · Released under the [MIT License](LICENSE)
