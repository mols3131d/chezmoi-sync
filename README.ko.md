# chezmoi-sync

chezmoi가 마지막으로 적용한 상태를 기준으로 홈과 저장소의 변경 방향을 판단하고 동기화한다.

설치에는 Go 1.27.5 이상이 필요하다. 실행하려면 Git, chezmoi, Betterleaks가 PATH에 있어야 한다.
chezmoi 2.75.0과 Betterleaks 2.0.3에서 검증했다. 신뢰하는 저장소에서 파일 모드를 사용하고 훅과 Git 자동화는 끈다. 쓰기에는 하드 링크를 지원하는 파일 시스템이 필요하다.

```sh
go install github.com/mols3131d/chezmoi-sync@latest
```

`chezmoi-sync status`로 변경 방향을 확인한 뒤 `chezmoi-sync sync`로 미리 본다. 실제로 쓰려면 `--apply`를 추가한다.

오류가 나면 `written, recheck`로 표시된 파일과 현재 상태를 확인한 뒤 다시 시도한다. 명령과 옵션은 `chezmoi-sync --help`, 충돌 판단과 복구는 [chezmoi-sync-help](skills/chezmoi-sync-help/SKILL.md)를 참고한다.
