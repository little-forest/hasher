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

## 3. 中核データ型

### `Hash` — `hashcore/hash.go`

ハッシュ計算の結果を表す値。

| フィールド | 意味 |
| --- | --- |
| `Path` | ファイルパス |
| `Alg` | 使用したアルゴリズム |
| `Value` | ハッシュの生バイト列 |
| `ModTime` | ファイル更新時刻（**UNIX 秒**） |

**`ModTime` が秒単位である点が、拡張属性のナノ秒（`SPEC-XATTR-003`）との単位差の出どころ**である。TSV は `Hash` から生成されるため秒になり、属性は `os.FileInfo` から直接ナノ秒で書かれる。両者を突き合わせる処理は現状無いため問題は表面化していないが、将来 TSV の時刻でキャッシュ判定を行う場合はここが罠になる。

出力表現は `String()`（16進）、`Tsv()`、`Json()` の 3 つ。書式は `SPEC-FMT-001` 〜 `SPEC-FMT-003`。

### `HashAlg` — `hashcore/hashalg.go`

`crypto.Hash` に「アルゴリズム名」と「拡張属性名」を添えただけの薄いラッパ。

属性名は `user.hasher.` にアルゴリズム名を連結して**動的に生成**される。この一手で「アルゴリズムごとに属性を分ける」（`SPEC-XATTR-001`）が実現しており、新しいアルゴリズムを足しても属性名の管理表を増やす必要が無い。

アルゴリズム名は `crypto.Hash.String()` の結果からハイフンを除いて小文字化して得る（`SHA-1` → `sha1`）。名前の正規化を 1 箇所に閉じ込めるための処理。

**`crypto.Hash` で表せない実装は、名前で登録する。** imohash はランダムアクセスで標本を読むため `hash.Hash`（ストリームへの `Write`）に乗らない。`HashAlg` は `Alg crypto.Hash` を公開フィールドとして残したまま、非公開の `fileHasher` を持ち、`CalcHash` はどちらかの経路で計算する。`Alg` をインタフェースに置き換えなかったのは、公開フィールドの型が変わると下流のビルドが壊れるため（`SPEC-LIB-001`）。`fileHasher` が構造体の先頭にあるのは `fieldalignment` の指摘に従ったためで、意味は無い。

登録制にしたのは、imohash の実装を `hashcore/imohash` に分けて `hashcore` の依存を `pkg/xattr` 1 本に保つためである。`hashcore` は `hashcore/imohash` を知らず、`hashcore/imohash` の `init` が `RegisterFileHasher` を呼ぶ。`crypto/sha256` のブランクインポートと同じ構造で、利用側から見た手順も揃う。`NewHashAlgFromString` は `sha1` / `sha256` / `sha512` を先に `crypto.Hash` として解決し、それ以外を登録表から引く。この 3 つの名前を登録表に入れられないようにしているのは、同じ名前が 2 つの経路に分かれないようにするため。

`FileHasher` は呼び出しごとに生成する。imohash のインスタンスは呼び出しのたびに内部状態を `Reset` するので、共有すると並行実行で壊れるため。

### `HashStore` — `internal/hasher/hashstore.go`

**`{アルゴリズム名}:{16進}`（TSV の列 4 と同じ表記）をキー**、同じハッシュを持つ `Hash` のスライスを値とするマップ。重複検出（`SPEC-CLI-105`）のためのインデックスで、「同じ内容のファイルを引く」操作を O(1) にする。

キーにアルゴリズム名を含めるのは、16進がたまたま一致しても別アルゴリズム同士を一致させないため。TSV の読み込み（`LoadHashData`）でもアルゴリズムの不一致はエラーにしているが、ディレクトリと TSV を混ぜて読む経路もあるので、キーの側でも区別する。

### `DirDiff` / `FileDiff` / `DirPair` — `internal/hasher/dirdiff.go`, `filediff.go`, `dirpair.go`

差分比較のためのデータ構造。

- **`DirDiff`** — 1 ディレクトリ階層ぶんの比較単位。**ベース名をキー**とするマップで子を保持する。同名ファイルの突き合わせを O(1) にするための構造。
- **`FileDiff`** — 1 ファイルの差分状態。`ModTime` / `HashValue` / `Status` / `PairFileName`（リネーム時の対応相手）を持つ。**フルパスを保持せず**、親の `DirDiff` への参照とベース名から復元する。同じディレクトリのパス文字列を子の数だけ複製しないための設計。
- **`DirPair`** — 比較対象ディレクトリの対。「両方にある」「ベース側だけ」「ターゲット側だけ」の 3 状態を持つ。

`DiffStatus` の値と表示マークの対応は `SPEC-OUT-002`。

---

## 4. データフロー

`update -r` を例にした典型的な流れ。

```
引数のディレクトリ
      │
      ▼
[1] ファイル数の事前カウント        fsutil.CountAllFiles
      │                            進捗の分母を得るためだけに全走査する
      ▼
[2] ワーカープール起動              hasher.ConcurrentUpdateHash
      │
      ├── 列挙 goroutine ──> tasks チャネル
      │
      └── ワーカー goroutine
              │
              ▼
        [3] キャッシュ判定           hashcore.UpdateHashStrictly
              │  属性を読み、size / mtime と突き合わせる
              │
              ├─ 有効 ──> htime だけ更新して保存値を返す
              │
              └─ 無効 ──> [4] ハッシュ計算  hashcore.CalcHash
                                │  256KiB のバッファで読みながら計算
                                ▼
                          [5] 属性を書き込む
                                (他のアルゴリズムの属性を削除) → hash → htime → size → mtime の順
              │
              ▼
        [6] 結果を results チャネルへ / 進捗を Notifier へ通知
```

**[1] の事前カウントは全ファイルを 1 回余分に走査する。** 進捗の分母を出すためだけのコストであり、非 verbose 時は表示しないが**走査自体は実行される**。ファイル数が多いディレクトリでは無視できない待ち時間になる（課題 B13）。

**[5] の書き込み順序には意味がある。** ハッシュ値を最初に書き、検証の根拠となる `size` / `mtime` を最後に書くことで、途中で失敗した場合に「ハッシュはあるが size/mtime が古い」状態になる。次回実行時はこれを「変更あり」と判定して再計算するため、**中途半端な状態が自動的に修復される**。逆順だと「size/mtime は新しいがハッシュが古い」という、検出できない不整合が生じうる。

**他のアルゴリズムの属性は、ハッシュより前に削除する。** `size` / `mtime` は全アルゴリズムで共有されるため、新しい値を書いた後に古い sha1 が残っていると、それが有効と判定される（`SPEC-XATTR-005`）。削除を最初に置き、失敗したら以降を書かないことで、`size` / `mtime` が古いまま残り、次の実行では全アルゴリズムが再計算される。上の「中途半端な状態が自動的に修復される」性質がそのまま保たれる。

削除の対象を登録済みのアルゴリズムの一覧ではなくプレフィックスで決めるのは、このビルドが知らない名前の属性（将来のアルゴリズム、利用側が登録した名前）を取り残さないため。第 5 節の `clear` と同じ考え方である。列挙と削除は `clear` と同じ補助関数（`hashcore/xattr.go` の `removeXattrsIf`）を使う。

---

## 5. xattr キャッシュの実装

判定規則そのものは `SPEC-XATTR-005` を参照。ここでは実装上の判断を記す。

### 属性の読み取りはエラーを潰す

属性の取得は、失敗しても**エラーを返さず空文字列を返す**設計になっている（`hashcore/xattr.go`）。「属性が無い」と「属性が読めない」を区別せず、どちらも「キャッシュが無い」として扱う。

これは `SPEC-OVERVIEW-003` の「非対応ファイルシステムでも動く」を成立させるための判断である。xattr に対応しないファイルシステム上では属性の取得が常に失敗するが、この設計により**エラーを一切出さずに、単に毎回再計算するツール**として振る舞う。

代償として、権限不足などの本当に異常な失敗も黙って握りつぶされる。

### 属性の読み書きはファイルディスクリプタ経由

パス指定の API ではなく、開いたファイルのディスクリプタに対する API（`FGet` / `FSet` / `FList` / `FRemove`）を使っている。ハッシュ計算のためにどのみちファイルを開くので、パスから再度解決する手間と、その間にファイルが差し替わる可能性の両方を避けられる。

### 判定材料をサイズと更新時刻に限る理由

内容の変更を確実に検出するには内容を読む必要があり、それはハッシュ計算そのものになってしまう。キャッシュの目的は「読まずに済ませる」ことなので、`stat` で得られる情報だけで判定するのが必然的な帰結である。

この判定は保守的ではない（`SPEC-XATTR-005` に記したとおり、サイズと時刻を保った改変は検出できない）。厳密性が要る場合の逃げ道として `--force-update` が用意されている。

### 削除範囲をプレフィックスで決める

`clear` は属性を列挙し、`user.hasher` で始まるものだけを削除する（`SPEC-XATTR-006`）。削除対象の一覧を持たずプレフィックスで判定するため、**将来属性を追加しても `clear` の実装を変えなくてよい**。

---

## 6. 並行処理

### チャネル構成

`ConcurrentUpdateHash`（`internal/hasher/hasher.go`）は 3 本のチャネルで構成される。

| チャネル | バッファ | 役割 |
| --- | --- | --- |
| `tasks` | ワーカー数 × 3 | 列挙 goroutine → ワーカー。処理対象のパスを流す |
| `results` | なし | ワーカー → 集約ループ。1 件完了ごとに結果を流す |
| `inputDone` | なし | 列挙 goroutine → 集約ループ。列挙完了時に総数を 1 回だけ流す |

`tasks` にバッファを持たせるのは、列挙（I/O 律速）とハッシュ計算（CPU・I/O 律速）の速度差を吸収するため。ワーカー数の 3 倍という値に強い根拠は無い。

### 総数が後から確定する問題への対処

ファイルの列挙は処理と並行して進むため、**集約ループが動き始めた時点では総数が分からない**。実装は総数の初期値を `-1` にし、「総数が確定していて、かつ完了数が総数に達した」ときだけループを抜ける。これにより、列挙が終わる前に完了数が一時的に既知件数と並んでも打ち切られない。

総数が未確定の間は進捗表示に `-1` が出うる（`SPEC-OUT-003`）。

### ワーカー数の決定

`adjustNumOfWorkers` が要求値を CPU 数で丸める。

- CPU 数が 2 以下 → 1
- それ以外 → 最大 `CPU数 - 1`

1 コア余らせるのは、進捗描画とファイル列挙に回すため。

ただし `SPEC-LIMIT-005` のとおり、**呼び出し側が要求値を 1 に固定しているため、この調整ロジックは現在まったく効いていない。** 並列化の枠組みは完成しているが、有効化されていない状態である（課題 B14）。

---

## 7. 進捗通知の抽象化

`internal/hasher` は画面に何をどう出すかを知らない。処理の節目を `ProgressNotifier` インタフェースに通知するだけで、描画は `cmd` 側の実装が担う。

```
hasher.ProgressNotifier （インタフェース）
   ├── cmd.HasherProgressNotifier   … ANSI カーソル制御で多段表示
   └── cmd.StdioProgressNotifier    … 描画しない（エラー・警告のみ stderr）
```

この分離により、`internal/hasher` は verbose かどうかを判断せずに済み、テストではモックを差し込める。

### `HasherProgressNotifier`

通知をチャネルに積み、専用の goroutine が順に描画する**イベント駆動**の構造。複数のワーカーから同時に通知が来ても、描画は 1 つの goroutine に直列化されるため画面が壊れない。

ワーカーごとに固定の行を割り当て、カーソルを上下に動かして該当行だけを書き換える。エラーや警告は最下段に行を挿入して割り込ませる。

verbose でない場合、描画メソッドはすべて即座に return する。**ただしエラー表示だけは verbose に関係なく出力される** — 進捗が見えない場合でも失敗は伝える必要があるため。

### `StdioProgressNotifier`

ほぼ空実装。エラーと警告だけを色付きで stderr に出す。`list-hash` を標準出力に流す場合など、進捗描画が邪魔になる場面で使われる。

---

## 8. ディレクトリ差分アルゴリズム

外から見た結果とマークの意味は `SPEC-CLI-104` / `SPEC-OUT-002` を参照。

### ディレクトリ内の比較 — 3 パス方式

`DirDiff.Compare` は次の 3 段階で突き合わせる。**安い判定から順に適用し、確定したものを候補から外していく**構造になっている。

| パス | 判定 | 計算量 |
| --- | --- | --- |
| 1 | **同名**のファイル同士を突き合わせる | マップ参照で O(1) |
| 2 | 残りのうち**ハッシュが一致**するものをリネームとみなす | 線形探索 |
| 3 | なお残ったものを追加／削除に確定 | — |

同名での突き合わせを先に済ませることで、リネーム検出の線形探索にかかる対象を「名前が変わったもの」だけに絞り込める。大半のファイルが同名のまま残る通常のケースでは、パス 2 の対象はごく少数になる。

**パス 2 で候補が複数見つかった場合はリネームとみなさない。** 同じ内容のファイルが複数あるとき、どれとどれが対応するかを決める根拠が無いためである。恣意的に 1 つを選ぶより、追加と削除として報告するほうが誤解を招かないという判断。

### 比較結果は和集合になる

パス 3 で「相手側にしか無いファイル」を自分側のマップに取り込むため、比較後の `DirDiff` は**両者の和集合**を持つ。呼び出し側は片方を走査するだけで追加・削除の両方を列挙できる。

### ツリー全体の比較 — 集合演算

`DirDiffRecursively` は、まず両ツリーの**ルートからの相対ディレクトリパス**を集合として構築し、集合演算で 3 つに分類する。

| 演算 | 結果 |
| --- | --- |
| ベース − ターゲット | ベース側にのみ存在 → 中身をすべて「追加」 |
| ターゲット − ベース | ターゲット側にのみ存在 → 中身をすべて「削除」 |
| 積集合 | 両方に存在 → `DirDiff.Compare` で中身を比較 |

ディレクトリを**パス名で突き合わせる**ため、ディレクトリ自体のリネームは検出できない（`SPEC-CLI-104`）。ファイルのリネーム検出をディレクトリに拡張するには、ディレクトリの「内容の同一性」を定義する必要があり、実装されていない。

**ディレクトリの比較は階層ごとに独立している。** ある階層の比較結果が他の階層に影響しないため、階層間をまたいだファイル移動はリネームとして検出されず、移動元の削除と移動先の追加になる。

> ⚠️ この集合の作り方が課題 B11（ルート直下のファイルが比較されない）の原因である。相対パスが空文字列になるルート自身が集合から除外されるため、ルート直下のファイルを含む `DirDiff` がどこにも作られない。

---

## 9. エラー処理方針

### `UpdateError` — 回復可能な失敗を区別する

「ハッシュの計算には成功したが、拡張属性の保存に失敗した」状態を表す専用のエラー型がある。この状態は**結果としては正しい値が得られている**ため、処理を止める理由が無い。次回実行時にキャッシュが効かないだけである。

### 二層の API

この区別を活かすため、更新処理は 2 つの入口を持つ。

| 関数 | 属性保存の失敗を | 使う場面 |
| --- | --- | --- |
| `UpdateHashStrictly` | **そのまま返す** | 呼び出し側が判断したい場合（`compare` など） |
| `UpdateHash` | **警告を出して握りつぶす**（`nil` を返す） | 大量処理で 1 件の失敗を止めたくない場合 |

大量のファイルを処理する経路は `UpdateHash` を使い、属性が保存できないファイルシステム上でも最後まで走り切る。

### エラーが集約されない箇所

`ConcurrentUpdateHash` はワーカーの結果を受け取るものの、**エラーを読まずに捨てている**。失敗は `ProgressNotifier` 経由で画面に出るだけで、戻り値には反映されない（課題 B4）。

`cmd` 層では、全サブコマンドが cobra の `RunE`（`func(*cobra.Command, []string) error`）で統一され、`SilenceUsage: true` を持つ。失敗の経路が 1 本になり、`SPEC-CLI-002` の終了コードは「error を返したか否か」だけで決まる。

例外は「終了コードだけで結果を伝える」2 箇所である。`compare` の差分検出と `dirdiff` の走査失敗は、**メッセージを出さない番兵エラー `errSilent`（`cmd/errors.go`）** を返し、両コマンドは `SilenceErrors: true` を持つ。こうしないと `compare` が差分を見つけるたびに `Error: ...` を出してしまい、「何も出力しない」という契約（`SPEC-CLI-103`）が壊れる。

`SilenceErrors` は本物のエラーの表示も止めてしまうため、この 2 コマンドは引数不足・ディレクトリでないパスといった実エラーを `printErr`（cobra と同じ体裁）で自分で表示してから `errSilent` を返す。`dirdiff` の引数個数チェックも同じ理由で `exactArgsOrSilent` を経由する。

---

## 10. ディレクトリ走査の現状

**走査の実装が 3 系統に分裂しており、挙動が揃っていない。** これは意図された設計ではなく、共通実装を作った後も個別実装が残り続けた結果である。

| 系統 | 場所 | 再帰 | シンボリックリンク | 権限エラー |
| --- | --- | --- | --- | --- |
| 共通実装 | `internal/fsutil/filewalker.go` | ○ | スキップする | 走査全体を中断 |
| 個別実装 | `internal/hasher/hasher.go` の列挙処理 | ○ | **スキップできていない**（B3） | 戻り値を破棄 |
| 1 階層のみ | `internal/hasher/dirdiff.go` の `DirDiff` 構築 | **×** | スキップする | エラーを返す |

共通実装を使っているのは `find` と一部の経路だけで、他の 6 箇所は標準ライブラリの走査を直接呼んでいる。

3 番目が非再帰なのは意図的である — `DirDiff` は「1 階層ぶんの比較単位」であり、階層をまたいだ再帰は `DirDiffRecursively` の集合演算が担当する（第 8 節）。

1 番目と 2 番目の差は整理されるべきものだが、統合すると `SPEC-LIMIT-001`（シンボリックリンク）の実際の挙動が変わるため、影響範囲の確認が要る。

---

## 11. 既知の実装上の課題

現行実装で確認された不具合・不整合。**いずれも未修正**である。`SPECS.md` の該当箇所からも参照されている。

番号は削除しても再利用しない。B1（`update` の握り潰し）と B12（`go.mod` の Go バージョン乖離）はレイアウト再編に伴って解消したため、表から落としてある。

### 動作に影響するもの

| # | 内容 | 位置 |
| --- | --- | --- |
| **B2** | ファイル種別判定がリンクを追跡する `os.Stat` を使っているため、シンボリックリンクとして判定される経路が実質的に存在しない。リンクを追跡しない `os.Lstat` はリポジトリ内で一度も使われていない | `hashcore/fileinfo.go:33` |
| **B3** | ファイル列挙でのリンク判定が、走査中のエントリではなく**走査ルートのパス**を評価している。配下のリンクが素通りする | `internal/hasher/hasher.go:140` |
| **B4** | `ConcurrentUpdateHash` が `tasks` チャネルを閉じないためワーカー goroutine が終了せずリークする。また結果チャネルの値を捨てているためエラーが集約されず、戻り値が常に `nil` になる | `internal/hasher/hasher.go:69-178, 94` |
| **B5** | TSV のパースに失敗した行でも、`nil` のまま格納処理に渡すため nil 参照で panic しうる | `internal/hasher/hashstore.go:97-105` |
| **B6** | `compare` がエラーを握りつぶし、「内容が違う」と「読めない」が区別できない（`SPEC-CLI-103`） | `cmd/compare.go:46-47` |
| **B7** | 進捗表示の実装に警告イベントの分岐が無く、警告を通知すると `Unknown event` として赤字で表示される。なお `internal/hasher` から警告を通知する箇所は現状無いため顕在化していない | `cmd/hasher_progress_notifier.go:170-182` |
| **B11** | `dirdiff` でルート直下のファイルが比較対象から漏れる。相対パスが空文字列になるルート自身を集合から除外しているため（第 8 節、`SPEC-CLI-104`） | `internal/hasher/dirdiff.go:255-272` |

### 表記・整合性の問題

| # | 内容 | 位置 |
| --- | --- | --- |
| **B8** | 更新マークが定数 `Mark_Updated`（`[UPDATE]`・緑）ではなくリテラル `"[UPDATED]"`（無色）で書かれており、コマンド間で表記が揃わない（`SPEC-OUT-001`）。同様に警告が `[WARN]` と `[WARNING]` で揺れている | `internal/hasher/hasher.go:170,243`, `internal/fsutil/fsutil.go:76` |
| **B9** | TSV 形式を説明するコメントが列 4 を「sha1 hash」としているが、実装は `{アルゴリズム}:{16進}` を出力する（`SPEC-FMT-001`） | `hashcore/hash.go:9-16` |
| **B10** | `README.md` のダウンロード URL とリリース成果物名が一致しない（`SPEC-OVERVIEW-002`） | `README.md`, `.goreleaser.yml` |

### 設計上の未完成箇所

| # | 内容 | 位置 |
| --- | --- | --- |
| **B13** | 進捗の分母を得るための事前カウントが、非表示時にも実行される（第 4 節） | `internal/hasher/hasher.go`, `internal/fsutil/fsutil.go` |
| **B14** | ワーカー数調整のロジックがあるが、呼び出し側が 1 を固定で渡すため機能していない（`SPEC-LIMIT-005`、第 6 節） | `cmd/update.go:90` |
| **B15** | シグナル context は `main.go` で張られ `cmd.Execute(ctx)` まで渡っているが、**下位層は context を受け取らない**ため中断は実効化されていない。`SIGINT` / `SIGTERM` を受けると `main` がプロセスを即座に終了させるだけで、書きかけの属性は巻き戻らない（`SPEC-LIMIT-004`） | `main.go`, `cmd/root.go` |
| **B16** | 出力先が端末かの判定が無く、色の抑止手段も無い（`SPEC-LIMIT-003`） | `internal/term/term.go` |
| **B17** | エラー型の判定に**パッケージ共有のグローバル変数**を判定先として渡しており、並行実行時にデータ競合になりうる。`internal/hasher` に閉じているため公開 API（`SPEC-LIB-001`）には露出しておらず、互換性を気にせず直せる | `internal/hasher/hasher.go:19,30` |
| **B18** | `Json()` がエスケープ無しの文字列組み立てで、CLI からは未使用（`SPEC-FMT-002`）。ただし `hashcore` の公開 API には含まれるため、安定版のタグを打つ前に片付ける必要がある | `hashcore/hash.go:52` |

---

## 12. テストの現状

テストは `hashcore` / `hashcore/imohash` / `internal/hasher` / `cmd` の 4 パッケージにある。`internal/term` と `internal/fsutil` にはテストが無い。

| ファイル | 対象 |
| --- | --- |
| `hashcore/hasher_test.go` | `CalcHash` の成功・失敗と、ファイルを閉じること |
| `hashcore/attrname_test.go` | **拡張属性名とアルゴリズム名の固定**（`SPEC-XATTR-001`〜`006` / `SPEC-LIB-001`） |
| `hashcore/helper_test.go` | ダミーファイル生成ヘルパ |
| `hashcore/hashalg_test.go` | `RegisterFileHasher` の登録・二重登録の panic、`imohash` を import しないと `NewHashAlgFromString("imohash")` が `nil` になること |
| `hashcore/update_test.go` | `UpdateHashStrictly` のキャッシュヒットと、他のアルゴリズムの属性の削除（内容が変わったときだけ消す、未知の名前も消す）。xattr 非対応なら skip |
| `hashcore/imohash/imohash_test.go` | 属性名、`imohash.SumFile` との一致（閾値の前後）、標本の外側の変更で値が変わらないこと、sha1 と混ぜたときの削除 |
| `internal/hasher/hasher_test.go` | `UpdateHash` の基本動作 |
| `internal/hasher/filediff_test.go` | `FileDiff` の生成 |
| `internal/hasher/dirdiff_test.go` | `DirDiff.Compare` の 6 シナリオ（全ステータスを網羅） |
| `internal/hasher/helper_test.go` | テスト用のダミーファイル生成・更新時刻操作ヘルパ |
| `cmd/update_test.go` | `update`（非再帰）が失敗時に error を返し、Usage を出さないこと（旧 B1 の回帰テスト） |
| `cmd/version_test.go` | `version` の出力書式（`SPEC-CLI-110`） |
| `cmd/algorithm_test.go` | `-a` の既定が sha1 であること、アルゴリズムごとの桁数、不正な値のエラー（`compare` / `dirdiff` を含む）、`-a imohash update` が書く属性 |
| `internal/hasher/hashstore_test.go` | `LoadHashData` のアルゴリズム検証（一致・不一致・未知）と、キーにアルゴリズムが含まれること |

**差分アルゴリズムの検証が最も厚い。** `dirdiff_test.go` は同一・追加・削除・リネーム・新旧の相違を組み合わせた 6 パターンを持ち、各シナリオの期待結果がコメント図で示されている。

ヘルパにはファイルのコピー後に**更新時刻を元ファイルに合わせる処理**があり、これが「同一」判定を成立させる前提になっている。差分判定が更新時刻に依存するため、テストの再現性にはこの操作が不可欠。

`attrname_test.go` はパッケージ名の変更が属性名に漏れることを防ぐためだけに置かれている。`hashcore` が公開ライブラリになった以上、属性名は Go の識別子とは独立した外部契約であり、リファクタリングで一緒に動いてはならない。

`cmd` のテストはグローバルな `rootCmd` を共有するため、`SetArgs` / `SetOut` / `SetErr` を `t.Cleanup` で必ず戻す。フラグの値も `Execute` をまたいで残るので、`-a` を渡したテストは既定値に戻す（`cmd/algorithm_test.go` の `runRoot`）。

### 検証されていない領域

- ツリー全体の再帰比較（`DirDiffRecursively`）— 課題 B11 が見逃されていた理由
- TSV のパースのうち、アルゴリズム検証以外（列不足などの不正な行）— 課題 B5 が該当
- ワーカープールとワーカー数調整 — 課題 B4 / B14 が該当
- TSV / JSON の出力書式
- `compare` / `dirdiff` / `clear` / `show` / `find` / `list-hash` / `duplicate` の CLI 層（`-a` の検証を除く）— 課題 B6 が該当

**課題 B4・B5・B11 がいずれも未テスト領域で起きている**点は、テストの手薄な箇所と不具合の分布が一致していることを示している。旧 B1 も同じ理由で見逃されていたため、修正と同時に `cmd/update_test.go` を追加した。

`internal/hasher/hasher_test.go` には拡張属性の保存を検証するコードがコメントアウトされて残っている。ファイルシステムが xattr に対応しない環境（RAM ディスクなど）でのテスト失敗を避けるための措置と思われる。

---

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
