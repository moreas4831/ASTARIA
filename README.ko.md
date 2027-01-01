# ASTARIA

[English](README.md) | 한국어

재현 가능한 해석과 자동화를 위한 구조화된 토큰 아키텍처(A Structured Token Architecture for Reproducible Interpretation and Automation)

ASTARIA는 사전에 정의된 규칙에 따라 프롬프트를 해석합니다.
모르는 내용은 지어내지 않고 물어봅니다.

## 예제

```markdown
# You are a friendly assistant.

# Guardrails

- Do not access the network.

# Instructions

<!-- Take a deep breath and think step by step. -->
Please **print** "Hello, World!"
```

```console
$ astaria run hello.astr
Hello, World!
```

ASTARIA의 코드와 문서는 AI로 작성했습니다.

[홈페이지](https://moreas4831.github.io/ASTARIA/) | [문법 가이드](https://moreas4831.github.io/ASTARIA/#docs) | [튜토리얼](https://moreas4831.github.io/ASTARIA/#learn) | [다운로드](https://moreas4831.github.io/ASTARIA/#download)

## 라이선스

[MIT](LICENSE)
