# ASTARIA

English | [한국어](README.ko.md)

A Structured Token Architecture for Reproducible Interpretation and Automation

ASTARIA interprets your prompts according to a predefined set of rules.
When it doesn't know something, it asks instead of making it up.

## Example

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

ASTARIA's code and documentation were written by AI.

[Website](https://moreas4831.github.io/ASTARIA/en.html) | [Syntax guide](https://moreas4831.github.io/ASTARIA/en.html#docs) | [Tutorial](https://moreas4831.github.io/ASTARIA/en.html#learn) | [Download](https://moreas4831.github.io/ASTARIA/en.html#download)

## License

[MIT](LICENSE)
