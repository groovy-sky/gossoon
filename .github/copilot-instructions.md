# gossoon repository instructions

## Git workflow

- Commit and push changes directly to `main` (for example `git push origin HEAD:main` when working from a worktree) rather than creating or pushing separate feature or `agents/*` branches, unless explicitly asked otherwise.
- After pushing to `main`, fast-forward the primary local checkout so `main` stays synchronized with `origin/main`.

## Verification

Run from the repository root before pushing:

```sh
go run ./cmd/gossoon validate --root .
go mod tidy
git diff --exit-code -- go.mod go.sum
go vet ./...
go test -race ./...
```
