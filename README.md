# chezmoi-sync

chezmoi가 마지막으로 적용한 상태를 기준으로 홈과 저장소의 변경 방향을 판단하고 동기화한다.

Go 1.24 이상에서 `go install github.com/mols3131d/chezmoi-sync@latest`로 설치한다. 실행하려면 Git, chezmoi, Betterleaks가 PATH에 있어야 한다.

## 데일리 커맨드

| 명령                          | 동작                                      |
| ----------------------------- | ----------------------------------------- |
| `chezmoi-sync status`         | 파일별 변경 방향 확인                     |
| `chezmoi-sync update`         | 원격 변경을 저장소에만 반영하고 상태 확인 |
| `chezmoi-sync sync --dry-run` | 파일을 쓰지 않고 충돌과 민감정보 검사     |
| `chezmoi-sync sync --apply`   | 검사 후 동기화하고 결과 검증              |

경로를 생략하면 변경 파일 전체가 대상이다. 한 파일만 적용하려면 `chezmoi-sync sync --apply .gitconfig`처럼 홈 기준 경로를 지정한다.

## 퀵 룩업

| 표시     | 의미                                                       |
| -------- | ---------------------------------------------------------- |
| `re-add` | 홈에서만 수정 → 저장소에 반영                              |
| `apply`  | 저장소에서 추가·수정 → 홈에 반영                           |
| `review` | 동기화 중단. `chezmoi diff`로 양쪽 변경이나 삭제 여부 확인 |
| `behind` | 마지막으로 확인한 원격보다 뒤처진 커밋 수                  |

`sync`는 기본적으로 미리보기만 수행한다. 자동 커밋과 푸시는 하지 않는다.
