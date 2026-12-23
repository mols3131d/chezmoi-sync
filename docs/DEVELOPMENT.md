# 개발 가이드

Go 1.24 이상으로 빌드한다. 통합 테스트에는 Git, chezmoi, Betterleaks가 필요하다. mise를 사용한다면 저장소 루트에서 `mise install`로 [개발 도구](../mise.toml)를 설치한다. Git은 별도로 준비한다.

| 명령 | 용도 |
| --- | --- |
| `go run . --help` | CLI 실행 확인 |
| `go test -short ./...` | 외부 명령 없이 단위 테스트 실행 |
| `go test -count=1 ./...` | 임시 홈과 로컬 Git 저장소에서 통합 테스트까지 실행 |
| `go fmt ./...` | 소스 포맷 |
| `go vet ./...` | 정적 검사 |
| `go build -trimpath .` | 현재 플랫폼용 실행 파일 빌드 |

`main.go`는 진입점이다. 인자 처리와 출력은 `internal/cli`에, 변경 판정과 외부 명령 호출은 `internal/syncer`에 둔다. 테스트는 대상 패키지에 함께 둔다.

직접 실행한 `go run . sync --apply`는 실제 홈과 원본을 변경한다. 쓰기 동작을 시험할 때는 통합 테스트를 사용한다.
