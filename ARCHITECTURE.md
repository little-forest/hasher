# ARCHITECTURE.md — hasher 内部構造

hasher の**内部実装とその理由**を記述する文書。モジュール構成、中核となるデータ型、アルゴリズム、設計判断の背景を扱う。

CLI の契約・出力形式・拡張属性の仕様といった**外から見える振る舞い**は [SPECS.md](./SPECS.md) が正典であり、本書では `SPEC-XXX-nnn` の ID で参照する。**同じ事実を両方には書かない。**

記載内容は 2026-08-23 時点の `refactor/go-cli-alignment` に基づく。

---

## 1. 全体像

リポジトリルートがモジュールルート。依存は一方向で、循環は無い。

```
main
 └─> cmd              … CLI 層。cobra によるコマンド定義、引数解釈、画面出力
      └─> internal/hasher  … ワーカープール、TSV 出力、HashStore、差分アルゴリズム
           ├─> hashcore         … ★公開ライブラリ。ハッシュ計算と xattr の読み書き
           │    ^
           │    └── hashcore/imohash … imohash を hashcore に登録する（cmd がブランクインポート）
           ├─> internal/term    … 色・マーク・診断メッセージ・カーソル制御
           └─> internal/fsutil  … ディレクトリ走査、ファイル数カウント
```

| パッケージ | 責務 | 依存先 |
| --- | --- | --- |
| `cmd` | ユーザーとの接点。フラグを解釈し、下位層を呼び、結果を描画する | `hashcore`, `internal/*` |
| `hashcore` | ハッシュ計算と拡張属性の読み書き。**画面に何も書かない**。外部アプリへ公開する（`SPEC-LIB-001`） | `pkg/xattr` のみ |
| `hashcore/imohash` | `init` で imohash を `hashcore` に登録する。使う側がブランクインポートする | `hashcore`, `kalafut/imohash` |
| `internal/hasher` | ハッシュを土台にした業務ロジック。画面出力の判断は持たず、進捗は抽象インタフェース経由で通知する | `hashcore`, `internal/term`, `internal/fsutil` |
| `internal/term` | 端末への出力に関わる道具 | `morikuni/aec` |
| `internal/fsutil` | ディレクトリ走査とファイル数カウント | `hashcore`, `internal/term` |

`main.go` は極小で、`signal.NotifyContext` でシグナル context を張って `cmd.Execute(ctx)` を呼ぶ。`crypto/sha1` のブランクインポートも残っているが、`hashcore` 自身が登録しているので重複である。選べるアルゴリズムの実装（`sha256` / `sha512` / `hashcore/imohash`）は `cmd/algorithm.go` がブランクインポートで登録する。`main.go` に置かないのは、`main` を通らずに `rootCmd` を動かす `cmd` のテストでも選べるようにするため。`os.Exit` を呼ぶのはここだけ（課題 B15 も参照）。

**`hashcore` は `internal/*` を一切 import しない。** これは外部利用者から見た依存を `pkg/xattr` 1 本に保つための制約であり、逆向き（`internal/*` → `hashcore`）だけを許す。

### 設計上の中心的な発想

**「ハッシュ値をファイル自身に住まわせる」** ことが、このツールの設計を貫く発想である。ハッシュ値を別のデータベースやインデックスファイルに持つと、ファイルの移動・リネームで対応が壊れ、同期の仕組みが必要になる。拡張属性に置けばファイルと一緒に動くため、その問題が消える。

この選択の代償として、拡張属性に対応しないファイルシステムでは機能が縮退する。実装はこれをエラーにせず「キャッシュが無い」として毎回再計算する方向で吸収している（`SPEC-OVERVIEW-003`）。

---

## 目次

第 2 節以降は、トピックごとのファイルに分けてある。

| ファイル | 範囲 |
| --- | --- |
| [docs/architecture/packages.md](./docs/architecture/packages.md) | 2. パッケージ構成（各パッケージのファイルと役割、外部依存） |
| [docs/architecture/core.md](./docs/architecture/core.md) | 3. 中核データ型、4. データフロー、5. xattr キャッシュの実装 |
| [docs/architecture/concurrency.md](./docs/architecture/concurrency.md) | 6. 並行処理、7. 進捗通知の抽象化 |
| [docs/architecture/dirdiff.md](./docs/architecture/dirdiff.md) | 8. ディレクトリ差分アルゴリズム |
| [docs/architecture/errors.md](./docs/architecture/errors.md) | 9. エラー処理方針 |
| [docs/architecture/known-issues.md](./docs/architecture/known-issues.md) | 10. ディレクトリ走査の現状、11. 既知の実装上の課題（B2〜B18） |
| [docs/architecture/testing.md](./docs/architecture/testing.md) | 12. テストの現状 |
| [docs/architecture/build.md](./docs/architecture/build.md) | 13. ビルドとリリース |
