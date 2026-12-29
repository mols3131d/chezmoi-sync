# chezmoi-sync

chezmoi가 마지막으로 적용한 상태를 기준으로 홈과 저장소의 변경 방향을 판단하고 동기화한다.

설치에는 Go 1.27.5 이상이 필요하다. 실행하려면 Git, chezmoi, Betterleaks가 PATH에 있어야 한다.
chezmoi 2.75.0과 Betterleaks 2.0.3에서 검증했다. 신뢰하는 저장소에서 파일 모드를 사용하고 훅과 Git 자동화는 끈다.

```sh
go install github.com/mols3131d/chezmoi-sync@latest
```

`chezmoi-sync status`로 변경 방향을 확인한 뒤 `chezmoi-sync sync`로 미리 본다. 실제로 쓰려면 `--apply`를 추가한다.

동기화할 파일을 쓰고 있는 프로그램은 먼저 닫는다. 로컬 파일 시스템 사용을 권장한다. Linux에서는 가능할 때 읽기 임대 기능을 사용한다. 이 기능이 없으면 마지막 검사와 파일 교체 사이에 다른 프로그램이 저장한 내용이 사라질 수 있다.

Linux에서 특수 권한 비트, 사용자 확장 속성, POSIX 접근 제어 목록이나 파일 기능 권한이 설정된 파일은 수동으로 검토한다. 파일을 교체할 때 이 설정을 새 파일에 그대로 옮길 수 없어 자동 교체를 중단한다.

## 동기화 직전 상태로 복원하기

한 파일만 동기화해도 쓰기 전에 로컬 관리 대상 전체를 저장한다. 스냅샷에는 평문 비밀 정보가 들어갈 수 있다. 대상 디렉터리별로 [보관 개수](docs/PRE_SYNC_SNAPSHOTS.md#snapshot-retention)를 설정할 수 있으며 기본값은 완료된 스냅샷 3개다. 홈의 `.chezmoi-sync` 디렉터리는 Git과 관리 대상에서 제외하고 본인만 접근하도록 설정한다.

`chezmoi-sync status -v`로 목록을 보고 `chezmoi-sync restore 1`로 가장 최근 스냅샷의 복원 내역을 확인한다. 동기화할 때 선택하지 않은 파일도 홈과 저장소 양쪽에서 바뀔 수 있다. 내용을 확인한 뒤 `chezmoi-sync restore --apply 1`로 복원한다. 이후 편집을 잃는다는 경고가 나오면 보관할 내용을 따로 저장하고 삭제에 동의할 때만 `--force`를 추가한다. 미리보기 이후 대상이 바뀌면 다시 미리 봐야 한다.

오류가 나면 일부 파일이 이미 바뀌었을 수 있다. `chezmoi-sync status`로 미완료 경로를 찾고 `chezmoi-sync recover 경로`로 점검한다. 양쪽 파일과 보관된 원본을 확인한 뒤 `chezmoi-sync recover --apply 경로`로 기준 기록을 확인하거나 복구한다. 복구 명령은 파일 본문을 변경하지 않는다.

명령과 옵션은 `chezmoi-sync --help`, 충돌 판단과 복구는 [chezmoi-sync-help](skills/chezmoi-sync-help/SKILL.md)를 참고한다.
