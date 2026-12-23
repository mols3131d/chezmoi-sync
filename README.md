# chezmoi-sync

chezmoi가 마지막으로 적용한 상태를 기준으로 홈과 저장소의 변경 방향을 판단하고 동기화한다.

설치에는 Go 1.27.5 이상이 필요하다. 실행하려면 Git, chezmoi, Betterleaks가 PATH에 있어야 한다.

```sh
go install github.com/mols3131d/chezmoi-sync@latest
```

명령과 옵션은 `chezmoi-sync --help`, 충돌 판단과 복구는 [chezmoi-sync-help](skills/chezmoi-sync-help/SKILL.md)를 참고한다.
