# 경계 사례

## 문법 경계와 이전 표기

각 행은 필요한 변수·타입·작업이 이미 선언된 독립 사례다. 첫 열은 허용하는 표기, 둘째 열은 대응하는 컴파일 오류다. 이름의 대소문자 차이는 별개 이름으로 처리한다.

| 허용 | 거부 | 판정 기준 |
|---|---|---|
| ``Let `_가격2` be 1.`` | ``Let `2가격` be 1.`` | 선행 숫자 금지. 공백·하이픈도 불가 |
| ``Print $`and` + 1$.`` | `Print $and + 1$.` | 일반 예약어 이름에는 백틱 필요. `$bitwise.and(5,3)$`는 허용 |
| `Could you please **print** "OK"?` | `Please, please print "OK".` | 접두어 중복 금지 |
| `Print "Price: $10".` | `Print $10.` | 문자열 밖의 수식 미종결 |
| `Print "'${name}'".` | `Print '${name}'.` | 작은따옴표는 문자열의 구분자가 아님 |
| `Perform $Notify(user)$.` | `Perform Notify with user.` | 단독 실행도 수식 호출 |
| ``Let `n` be $Count(...items)$.`` | ``Let `n` be the result of Count with each element of `items`.`` | 영어 호출·펼치기 폐기 |
| `Print $square.Area(5)$.` | ``Print the result of Area from `square` with 5.`` | 외부 함수 출처와 괄호 |
| `Set $order.total$ to 5.` | ``Set the `total` of `order` to 5.`` | 필드는 점으로만 접근 |
| `Set $items[i]$ to 5.` | `Set $items[i] + 1$ to 5.` | 계산 결과는 저장 위치가 아님 |
| ``Set `q` and `r` to $Divide(10, 3)$.`` | `Set $(q,r)$ to $Divide(10,3)$.` | 분해 대상은 `and`로 연결 |
| `If $Check(order)$, print "OK".` | ``If `order` is valid, print "OK".`` | 일반 유효성 술어 제외 |

## 실행 경계

### 동시 출력과 결과 수집

```text
Task: Announce
    Inputs: `label`
    Print "[", `label`, "]".
    Return `label`.

Let `results` be the results of the following concurrent tasks:
    - Run $Announce("A")$.
    - Run $Announce("B")$.
```

```text
Start $Announce("A")$ in the background as `first`.
Start $Announce("B")$ in the background as `second`.
Wait for `first` or `second` to finish.
Print "One or more finished.".
Let `results` be $waitForResults(second, first)$.
Print $results[0].value$, $results[1].value$.
```

### 호출과 행동 제한

```markdown
# References
- files

# Instructions
Task: Save
    Perform $files.writeText("report.txt", "draft")$.

Task: Preview
    Guardrails:
        - Do not write to files.
    Instructions:
        Perform $Save()$.

Perform $Preview()$.
```

### 테스트 초기화

```text
Task: Double
    Inputs: `x`
    Return $x * 2$.
    Examples:
        - Input: 3
          Output: 6

Print "Starting the application".
```
