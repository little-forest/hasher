## 13. ビルドとリリース

### ビルド

GoReleaser でクロスコンパイルする。対象と成果物名は `SPEC-OVERVIEW-002`。

- **CGO は無効**。依存する外部ライブラリがすべて純 Go であるため静的バイナリにできる。
- バージョン情報（`SPEC-CLI-110` の 4 項目）は `-ldflags -X` で `cmd` パッケージの変数に埋め込む。`main.go` はこれに関与しない。モジュールルートがリポジトリルートなので、`-X` のパスは `github.com/little-forest/hasher/cmd.<変数>` になる。
- 再現ビルドのためコミット日時をタイムスタンプに使う。
- RPM は GoReleaser 組み込みの nFPM で作る。CentOS 7 の rpm 4.11 は zstd 圧縮のペイロードを読めないため、nFPM の既定値に頼らず `gzip` を明示している。

タスクランナーは [go-task](https://taskfile.dev/)。`Taskfile.yml` が入口になる。

```bash
task build             # 現在のプラットフォームのみ。dist 配下のバイナリへ ./hasher を張る
task build-all         # 全プラットフォーム
task release-snapshot  # publish なしのスナップショットリリース
task test
task lint
```

`task build` が作る `./hasher` シンボリックリンクと `dist/` は `.gitignore` 済み。`-X` の注入が生きているかは、ビルド後に `./hasher version` がバージョンを `dev` 以外で返すかで確認できる。

### CI

| ワークフロー | 起動条件 | 内容 |
| --- | --- | --- |
| `ci.yaml` | `main` への push、および PR | lint → build → test |
| `release.yml` | `vX.Y.Z` 形式のタグ push | GoReleaser でリリース |
| `go-mod-fix.yml` | Renovate のブランチへの push | 依存更新で壊れた `go.sum` を自動修正 |

CI は単一環境（Linux）でのみ実行され、クロスコンパイルの検証やカバレッジ収集は行っていない。

起動条件のパスフィルタには `.goreleaser.yml` と `Taskfile.yml` が含まれるため、**リリース設定を壊す変更は PR の時点で検出される**。

### 開発ツール

- **aqua** — CLI ツールのバージョン管理。Go コンパイラ本体・GoReleaser・Task を `aqua.yaml` で固定する。Go のバージョンは CI の `setup-go` と同じものを指す。
- **pre-commit** — コミット前に `go fmt`・`go mod tidy`・`golangci-lint` を実行する。
- **golangci-lint** — `govet`・`errcheck`・`staticcheck`・`misspell` を有効化。`unused` は無効。`govet` は全チェックを有効にしているため、変数の取り違え（旧 B1）は検出されうる状態にあった（当時は `nolint` で抑止されていた）。
- **Renovate** — 依存関係の更新。

```bash
aqua i -l          # 開発ツールを導入
pre-commit run -a  # 全ファイルをチェック
task test          # テスト実行
```
