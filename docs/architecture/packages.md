## 2. パッケージ構成

### `cmd/` — CLI 層

| ファイル | 役割 |
| --- | --- |
| `root.go` | ルートコマンド定義、永続フラグ、`Execute(ctx) error` |
| `errors.go` | `errSilent` センチネルと、`SilenceErrors` を付けたコマンドが自前でエラーを表示するための補助 |
| `algorithm.go` | `--algorithm` の選択肢と、ルートの `PersistentPreRunE` で値を `HashAlg` に解決する処理。アルゴリズム実装の登録 |
| `calc.go` `update.go` `compare.go` `dirdiff.go` `duplicate.go` `find.go` `clear.go` `list_hash.go` `show.go` `version.go` | 各サブコマンドの実装。1 コマンド 1 ファイル |
| `hasher_progress_notifier.go` | ANSI カーソル制御による多段進捗表示 |
| `stdio_progress_notifier.go` | 進捗を描画しない実装（エラー・警告のみ stderr へ） |

### `hashcore/` — 公開ライブラリ

外部アプリケーションが `go get` して使う唯一のパッケージ（`SPEC-LIB-001`）。

| ファイル | 役割 |
| --- | --- |
| `hasher.go` | 属性名の定数、キャッシュ判定、ハッシュ計算（`UpdateHashStrictly` / `CalcHash` / `GetHash`） |
| `hash.go` | `Hash` 型と各種文字列表現（TSV / JSON / 16進） |
| `hashalg.go` | `crypto.Hash` の薄いラッパ。アルゴリズム名と属性名の対応、`RegisterFileHasher` による登録表 |
| `xattr.go` | 拡張属性の読み書き・列挙・削除 |
| `update_error.go` | 「計算は成功したが属性の保存に失敗した」を表すエラー型 |
| `fileinfo.go` | ファイル種別判定と `OpenFile` |

**なぜ `OpenFile` / `CheckFileType` がここにあるのか。** これらは走査ユーティリティの一部に見えるが、`hashcore` の関数が直接必要とする。`internal/fsutil` 側に置くと `hashcore` → `internal/fsutil` → `internal/term` → `morikuni/aec` と芋づるで引き込まれ、公開ライブラリの依存グラフに色ライブラリと stderr への書き込みが混入してしまう。依存 1 本を守るため、純粋なファイル種別判定だけを `hashcore` 側に置いている。

サブパッケージ `hashcore/imohash` は `imohash.go` 1 ファイルで、`init` から `RegisterFileHasher` を呼ぶだけの薄い層である（理由は第 3 節 `HashAlg`）。

**属性名は `hashcore` というパッケージ名に追随しない。** `Xattr_prefix = "user.hasher"` はパッケージ構成と無関係なリテラルであり、変えると既存のキャッシュが全て無効になる（`SPEC-XATTR-001`〜`006`）。`hashcore/attrname_test.go` がこれを機械的に固定している。

### `internal/hasher/` — ハッシュを土台にした業務ロジック

| ファイル | 役割 |
| --- | --- |
| `hasher.go` | 警告表示を伴う `UpdateHash`、ワーカープール、ファイル列挙、TSV 出力 |
| `hashstore.go` | アルゴリズム名とハッシュ値をキーにしたインメモリインデックス。TSV の読み込み |
| `dirdiff.go` | ディレクトリ単位の差分、ツリー全体の再帰比較 |
| `filediff.go` | ファイル単位の差分と `DiffStatus` |
| `dirpair.go` | 比較対象ディレクトリの対 |
| `progress_notifier.go` | 進捗通知インタフェース |

`Err_updateError`（`errors.As` に渡すセンチネル）は唯一の利用者である `UpdateHash` と同じここに置く。公開してしまうと課題 B17 のデータ競合が公開 API の互換性の縛りになるため。

### `internal/term/` — 端末出力

| ファイル | 役割 |
| --- | --- |
| `term.go` | 色定数、ステータスマーク、`ShowWarn` / `ShowError` / `ShowErrorMsg`、カーソル制御 |

### `internal/fsutil/` — ファイルシステム走査

| ファイル | 役割 |
| --- | --- |
| `fsutil.go` | `CleanPath`、ファイル数カウント |
| `filewalker.go` | ディレクトリ走査の共通実装 |

### 外部依存

| ライブラリ | 用途 | 使うパッケージ |
| --- | --- | --- |
| `pkg/xattr` | 拡張属性の読み書き（ファイルディスクリプタ版 API を使用） | `hashcore` |
| `kalafut/imohash` | 部分ハッシュ imohash の計算（`SPEC-FMT-004`） | `hashcore/imohash` |
| `twmb/murmur3` | imohash が内部で使う MurmurHash3（推移的依存） | `hashcore/imohash` |
| `spf13/cobra` | CLI フレームワーク | `cmd` |
| `morikuni/aec` | ANSI エスケープシーケンスの生成（色・カーソル制御） | `cmd`, `internal/term` |
| `pkg/errors` | エラーのラップ | `internal/*` |
| `deckarep/golang-set/v3` | `dirdiff` のディレクトリ集合演算 | `internal/hasher` |
| `stretchr/testify` | テストのアサーション | テストのみ |

`go list -deps ./hashcore` に `aec` / `golang-set` / `pkg/errors` / `imohash` / `murmur3` / `internal/` が現れないことが、公開ライブラリの依存を 1 本に保てている証拠になる。

---
