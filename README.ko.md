# chezmoi-sync

chezmoi가 마지막으로 적용한 상태를 기준으로 홈과 저장소의 변경 방향을 판단하고 동기화한다.

설치에는 Go 1.27.5 이상이 필요하다. 실행하려면 Git, chezmoi, Betterleaks가 PATH에 있어야 한다.
chezmoi 2.75.0과 Betterleaks 2.0.3에서 검증했다. 신뢰하는 저장소에서 파일 모드를 사용하고 훅과 Git 자동화는 끈다. 쓰기에는 하드 링크를 지원하는 파일 시스템이 필요하다.

```sh
go install github.com/mols3131d/chezmoi-sync@latest
```

`chezmoi-sync status`로 변경 방향을 확인한 뒤 `chezmoi-sync sync`로 미리 본다. 실제로 쓰려면 `--apply`를 추가한다.

동기화할 파일을 쓰고 있는 프로그램은 먼저 닫는다. 기존 파일 교체에는 Linux 로컬 파일 시스템의 읽기 임대 기능이나 Windows의 파일 공유 제어가 필요하다. WSL에서는 Linux 파일 시스템을 사용한다. 9p로 연결된 Windows 드라이브에서는 기존 파일 교체를 거부한다.

Linux에서 특수 권한 비트, 사용자 확장 속성, POSIX 접근 제어 목록이나 파일 기능 권한이 설정된 파일은 수동으로 검토한다. 파일을 교체할 때 이 설정을 새 파일에 그대로 옮길 수 없어 자동 교체를 중단한다.

오류가 나면 일부 파일이 이미 바뀌었을 수 있다. `chezmoi-sync status`로 미완료 경로를 찾고 `chezmoi-sync recover 경로`로 점검한다. 양쪽 파일과 보관된 원본을 확인한 뒤 `chezmoi-sync recover --apply 경로`로 기준 기록을 확인하거나 복구한다. 복구 명령은 파일 본문을 변경하지 않는다. 홈의 `.chezmoi-sync` 디렉터리는 동기화 기록 전용으로 두고 관리 대상에서 제외한다.

명령과 옵션은 `chezmoi-sync --help`, 충돌 판단과 복구는 [chezmoi-sync-help](skills/chezmoi-sync-help/SKILL.md)를 참고한다.
