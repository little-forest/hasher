---
title: duplicate が不正な TSV 行で panic する不具合（B5）を直し、列数の固定もやめる
created: 2026-12-26
updated: 2026-12-26
status: 実装済み
---

対象ブランチ: `fix/tsv-malformed-line`

# 要求

````text
ghコマンドで GitHubの Issue #419 を参照して直して
````

参照先: https://github.com/little-forest/hasher/issues/419

`````text
duplicate: panics on a malformed TSV line (B5)

## 症状

`duplicate` に列が 4 個未満の行を含む TSV を渡すと、エラーを表示したあと nil 参照で panic する（終了コード 2）。

```console
$ printf '/a\ta\t123\n' > bad.tsv
$ hasher duplicate -s bad.tsv ./dir
invalid format : [/a a 123]
panic: runtime error: invalid memory address or nil pointer dereference
```

`SPEC-FMT-001` の「列が 4 個未満の行はエラーとして報告される」に反する。

## 原因

`internal/hasher/hashstore.go` の `LoadHashData` は、`parseHashLine` がエラーを返してもメッセージを stderr に出すだけで、戻り値の `nil` をそのまま `s.Put(hash)` に渡している。`Put` 内の `hashKey(hash)` / `hash.String()` で nil 参照になる。

列不足のほか、時刻のパース失敗・`:` が無い列 4・16進のデコード失敗でも同じ経路を通る。

ARCHITECTURE の既知の課題 **B5** にあたる（`docs/architecture/known-issues.md`）。

## 直し方の案

- エラーの行は `continue` で読み飛ばす（または読み込み全体を失敗にする。どちらにするかは SPECS で決める）
- 回帰テストを `internal/hasher/hashstore_test.go` に足す
- 直したら B5 の項目を削除し、SPECS の記述を合わせる
`````

# 設計: TSV の不正な行で読み込み全体を失敗させる

## 目的

`duplicate` に不正な行を含む TSV を渡したとき、panic せずに**どのファイルの何行目が何故だめか**を 1 行出して終了コード 1 で終わるようにする。あわせて、1 行目の列数によって正しい行まで読み飛ばされる不具合を直す。

正しい TSV を渡したときの出力と終了コードは一切変えない。

## 症状

`main` の 801561f をビルドし、`duplicate -s <TSV> ./dir` で 6 通りの入力を試した（2026-12-26）。

| 入力 | 今の結果 |
| --- | --- |
| 1 行目が 3 列 | `invalid format : [...]` の後に panic、終了コード 2 |
| 列 3 が数値でない | `failed to parse modTime : [...]` の後に panic、終了コード 2 |
| 列 4 の 16進が壊れている（`sha1:zz`） | `failed to patse tsv : [...]` の後に panic、終了コード 2 |
| 列 4 に `:` が無い | `invalid hash value format : [...]` の後に panic、終了コード 2 |
| 1 行目 4 列、2 行目 3 列、3 行目 4 列 | `bad2.tsv : record on line 2: wrong number of fields : [...]` を出して 2 行目を**読み飛ばし**、1・3 行目で照合して終了コード 0 |
| 1 行目 5 列、2 行目 4 列（正しい行） | **正しい 2 行目**が `wrong number of fields` で読み飛ばされ、終了コード 0 |

最初の 4 つが Issue の B5。最後の 2 つは Issue に無い別の症状で、調査中に見つかった。

## 原因

### B5: パース失敗の `nil` を格納している

`internal/hasher/hashstore.go` の `LoadHashData`（91 行目〜）:

```go
hash, err := s.parseHashLine(line, alg)
if errors.Is(err, errUnknownAlgorithm) || errors.Is(err, errAlgorithmMismatch) {
    return err
} else if err != nil {
    fmt.Fprintf(os.Stderr, "%s\n", err.Error())
}
s.Put(hash)   // err != nil のとき hash は nil
```

`parseHashLine` は 4 種類の失敗（列不足・時刻・`:` 無し・16進のデコード）で `nil` を返す。アルゴリズムの 2 種類だけが `return err` で抜け、残りは `Put(nil)` に落ちて `hashKey` の `hash.Alg` で nil 参照になる。

### 列数の固定: `csv.Reader` の既定の `FieldsPerRecord`

`LoadHashData` は `csv.Reader` の `FieldsPerRecord` を設定していない。既定値 0 は「1 行目の列数を以降の全行に要求する」意味なので、1 行目と列数が違う行は `r.Read()` が `ErrFieldCount` を返す。ループはこれを stderr に出して `continue` するため、

- 1 行目が 3 列なら、以降の正しい 4 列の行がすべて読み飛ばされる（1 行目自体は B5 で panic するので顕在化しない）
- 1 行目が 5 列なら、以降の正しい 4 列の行がすべて読み飛ばされ、終了コード 0 で照合結果から黙って消える

`SPEC-FMT-001` は列数を「4 列」としか言っておらず、1 行目に依存する振る舞いはどこにも書かれていない。意図した動きではない。

### 呼び出し側

TSV を読むのは `cmd/duplicate.go` の `loadHashData`（146 行目〜）だけで、`-s` / `-t` に渡したパスと位置引数の両方がここを通る。`LoadHashData` が返したエラーはそのまま `RunE` から返り、cobra が `Error: {メッセージ}` を出して終了コード 1 になる（`SPEC-CLI-002` / `SPEC-OUT-005`）。つまり **`LoadHashData` がエラーを返しさえすれば、CLI 側は何も変えずに正しく失敗する**。

### 読んだ既存設計文書

両方とも分割済み。本体（`SPECS.md` / `ARCHITECTURE.md`）は全文読んだ。

| 文書 | 読んだか | 今回の設計への効き方 |
| --- | --- | --- |
| `docs/specs/fmt.md` | 読んだ | `SPEC-FMT-001` の「読み込み時の扱い」が出発点で、今回改訂する。「列が 4 個未満の行はエラーとして報告される」は、報告した後どうなるかを言っていない |
| `docs/specs/cli.md` | 該当部分（`SPEC-CLI-001` / `002` / `105`）を読んだ | `SPEC-CLI-105` の「TSV のアルゴリズム」のメッセージ書式と「ハッシュデータの読み込みに失敗した場合のみ 1」を改訂する。`SPEC-CLI-002`（終了コードは 0/1 のみ）は縛る側で、今の 2（panic）を無くすのはこの規則に合わせること |
| `docs/specs/out.md` | 読んだ | `SPEC-OUT-005`（`Error: {メッセージ}` は cobra が出す）に乗る。変更は要らない |
| `docs/specs/overview.md` / `xattr.md` / `lib.md` / `limit.md` | 読んでいない | grep で `TSV` / `LoadHashData` / `FMT-001` を探し、`xattr.md` の時刻単位の注記（今回に効かない）以外は当たらなかった |
| `docs/architecture/known-issues.md` | 読んだ | B5 の項目。直したら削除する |
| `docs/architecture/errors.md` | 読んだ | 「`RunE` で error を返せば終了コードが決まる」経路に乗る。今回の設計を縛る方針は無い |
| `docs/architecture/core.md` | `HashStore` の節を読んだ | アルゴリズム不一致をエラーにしている理由が書いてある。不正な行も同じ扱いにするので、理由を一言足す |
| `docs/architecture/testing.md` | 読んだ | 「TSV のパースのうち、アルゴリズム検証以外 — B5」を未検証領域から外す |
| `docs/architecture/packages.md` | grep で当たった行だけ | `hashstore.go` の説明 1 行。今回の設計には効かない |
| `docs/architecture/concurrency.md` / `dirdiff.md` / `build.md` | 読んでいない | 範囲（並行処理・差分・ビルド）が無関係で、grep でも当たらなかった |

### 既にあって使えるもの

- **アルゴリズム不一致の失敗経路**（`errUnknownAlgorithm` / `errAlgorithmMismatch` で `return err`）── 不正な行もこの経路に合流させるだけでよい。新しいエラー型は要らない
- **`csv.Reader.FieldPos`** ── 直前に読んだレコードの物理的な行番号を返す。コメント行（`#`）も数えた行番号になるので、エディタで開いた位置と一致する
- **`hashstore_test.go` の `writeTsv`** ── TSV を一時ファイルに書くヘルパ。回帰テストはこれで書ける
- **`cmd/algorithm_test.go` の `runRoot`** ── `rootCmd` を動かして stdout/stderr/err を取るヘルパ。CLI 経由の確認に使える

## 決定

| # | 論点 | 決定 | 理由 |
| --- | --- | --- | --- |
| 1 | 不正な行の扱い | **最初の不正な行で読み込み全体を失敗させる**（終了コード 1）。読み飛ばしはしない | ユーザー確認済み。読み飛ばすと、その行のファイルが照合結果から黙って消え、`-m`（存在しないものだけ表示）で「全部ある」と誤って見える。アルゴリズム不一致を失敗にしている既存の理由（「黙って何も一致しなくなる」）と同じ考え方 |
| 2 | `csv.Reader` 自身が返すエラー（引用符の不整合など） | これも失敗にする（今は警告して `continue`） | 決定 1 と同じ理由。行の種類によって失敗したり読み飛ばしたりすると、利用者が結果を信用できる条件が説明できなくなる |
| 3 | 列数の固定 | **やめる**（`FieldsPerRecord = -1`）。列数は `parseHashLine` で行ごとに見る | ユーザー確認済み。1 行目の列数で以降の正しい行が弾かれるのは `SPEC-FMT-001` のどこにも書かれていない振る舞い。B5 と同じ関数・同じテストで直せる |
| 4 | 5 列以上の行 | 受け付け、5 列目以降は無視する | 今も 1 行目が 5 列なら受け付けている（その行は正しく読める）。「4 列未満はエラー」という `SPEC-FMT-001` の既存の線を動かさずに済む。厳しくすると、末尾にタブが付いただけの TSV が新たに失敗するようになる |
| 5 | エラーメッセージの書式 | `{TSVのパス}:{行番号}: {理由} : {行}`。cobra が前に `Error: ` を付ける | 1 ファイルに数千行ある TSV で、どこを直せばよいかが分からないと直しようがない。`パス:行番号:` はコンパイラや grep と同じ形で、エディタがそのまま飛べる。`{理由} : {行}` の部分は今の文言を残す |
| 6 | アルゴリズム不一致・未知のメッセージにも位置を付けるか | 付ける（決定 5 の書式に揃える） | 同じ関数から出る同じ種類のエラーで、位置の有無が揃わない理由が無い。`errors.Is` での判定は `%w` で包めば変わらない。既存テストは `Contains("algorithm mismatch : ")` なので通る |
| 7 | 16進のデコード失敗のメッセージの誤字 `failed to patse tsv` | `failed to parse tsv` に直す | 今回メッセージの書式を変えるので、同時に直しても利用者に二度変更を見せずに済む。この文言が出てくるのは `hashstore.go:150` の 1 箇所だけ（grep で確認） |
| 8 | `Put` に nil ガードを入れるか | 入れない | 不正な値を作った側（`LoadHashData`）で止めるのが原因の修正。`Put` で黙って捨てると、別の呼び出し元のバグを隠す |
| 9 | 失敗時に途中まで格納した `HashStore` | そのまま（巻き戻さない） | 呼び出し側の `loadHashData` はエラーなら `nil` を返して store を捨てる。`HashStore` は `internal` で、他に読む人がいない |
| 10 | 行番号の取り方 | `r.FieldPos(0)` の行番号を使う | 自前で数えるとコメント行や引用符で複数行にまたがるフィールドとずれる。`csv.Reader` が持っている値を使えば一致する |

## 変更点

### 1. `internal/hasher/hashstore.go` ─ `LoadHashData` と `parseHashLine`

- `r.FieldsPerRecord = -1` を足す（決定 3）
- `r.Read()` のエラーは `fmt.Errorf("%s: %w", path, err)` で返す（決定 2）。`csv.ParseError` 自身が行番号を持つので、ここでは行番号を足さない
- `parseHashLine` のエラーは、種類を問わず位置を付けて返す（決定 1・5・6・10）

```go
for {
    line, err := r.Read()
    if err == io.EOF {
        break
    } else if err != nil {
        return fmt.Errorf("%s: %w", path, err)
    }

    hash, err := s.parseHashLine(line, alg)
    if err != nil {
        lineNo, _ := r.FieldPos(0)
        return fmt.Errorf("%s:%d: %w", path, lineNo, err)
    }
    s.Put(hash)
}
```

- `parseHashLine` は変えない。ただし `failed to patse tsv` を `failed to parse tsv` に直す（決定 7）。`len(line) < 4` の判定は既にあり、`FieldsPerRecord = -1` にした後はこれが唯一の列数の検査になる
- `errUnknownAlgorithm` / `errAlgorithmMismatch` の上のコメントは「この 2 つだけが失敗させる」と読めるので、「不正な行はすべて失敗させる。その中でこの 2 つを区別するのは…」の趣旨に書き換える。修正後は `LoadHashData` が 2 つの番兵を `errors.Is` で見なくなり、参照するのは `parseHashLine` だけになる。それでもエラーの種類を判定できる形は残し、テストから `errors.Is` で確かめる
- `LoadHashData` の doc コメントを「不正な行があれば、位置付きのエラーで失敗する」に改める

関数のシグネチャは変えない。`cmd/duplicate.go` は変更不要（「原因 › 呼び出し側」）。

### 2. `internal/hasher/hashstore_test.go` ─ 回帰テスト

テーブル駆動で、各ケースについて「エラーになる」「メッセージに `hash.tsv:{行番号}: ` と理由が含まれる」ことを見る。panic しないことはテストが落ちないことで確かめられる。

| ケース | 期待 |
| --- | --- |
| 1 行目が 3 列 | エラー、`:1: invalid format : ` |
| 列 3 が数値でない | エラー、`:1: failed to parse modTime : ` |
| 列 4 に `:` が無い | エラー、`:1: invalid hash value format : ` |
| 列 4 の 16進が壊れている | エラー、`:1: failed to parse tsv : ` |
| 正しい行の後に 3 列の行 | エラー、`:2: invalid format : `（csv の `wrong number of fields` ではない） |
| コメント行の後に不正な行 | 行番号がコメント行を数えた値（`:2:`） |
| 1 行目 5 列、2 行目 4 列 | エラー無し、`Size() == 2` |
| 既存 3 件（一致・不一致・未知） | 今のまま通る。不一致・未知はメッセージに `hash.tsv:1: ` が付くことも足して見る |

### 3. `cmd/duplicate_test.go`（新規）─ CLI 経由の確認

`runRoot` で `duplicate -s <3列のTSV> <dir>` を動かし、`err` が非 nil で、そのメッセージが `{パス}:1: invalid format : ` を含むことを見る。B5 は「CLI からエラーが返らず panic する」不具合なので、`internal` のテストだけでなく `RunE` まで繋がっていることを 1 件押さえる。`cmd` のテストは `duplicate` を一度も通っていない（`docs/architecture/testing.md`）。

## やらないこと

| やらないこと | 理由 |
| --- | --- |
| 不正な行を読み飛ばすオプション（`--skip-invalid` など） | 要求に無い。必要になったら決定 1 の上に足せる |
| 全行を読んでから不正な行をまとめて報告する | 最初の 1 件で止めれば直す場所は分かる。まとめて出す形はメッセージ書式と終了コードの契約が増える |
| 5 列以上の行をエラーにする | 決定 4 |
| 列 4 に `:` の無い（アルゴリズムを持たない）旧形式の TSV を受け付ける | CLAUDE.md の「TSV loading is not backward compatible」に当たる別の論点。今回はエラーにする経路を panic からまともな失敗に変えるだけ |
| `Put` の nil ガード | 決定 8 |
| パス中のタブ・改行のエスケープ（`SPEC-FMT-001` の既知の制約） | 書き出し側の形式の問題で、読み込みの不正行の扱いとは別 |
| `AppendHashDataFromDirectory` のエラー処理（警告して続行） | ディレクトリから読む経路で、TSV の行とは別物。個々のファイルが読めないのは不正な入力ではない |
| `SPEC-CLI-105` の「`-s` も `-t` も無いとき空パスの stat エラーになる」注意 | 別の不具合で、今回の経路を通らない |

## 実装手順

変更は 1 ファイル＋テスト 2 ファイルで、フェーズには割らない。

1. `hashstore_test.go` に「変更点 2」のテストを足し、今の実装で panic・失敗することを確かめる
2. `hashstore.go` を「変更点 1」のとおり直し、テストを通す
3. `cmd/duplicate_test.go` を足す
4. `task test` と `golangci-lint run` を通す
5. 「検証 › 手動」を実行する
6. 「実装後に更新する文書」を反映する（B5 の削除を含む）

## 検証

### 自動

| 対象 | 確認すること |
| --- | --- |
| `internal/hasher/hashstore_test.go` | 「変更点 2」の全ケース。不正な 4 種類がいずれも panic せずエラーになること、行番号がコメント行を数えること、5 列の 1 行目の後の正しい行が読まれること |
| 同上（変わらないこと） | 既存の一致・不一致・未知の 3 件が通ること。`errors.Is(err, errAlgorithmMismatch)` / `errUnknownAlgorithm` が位置で包んだ後も真であること |
| `cmd/duplicate_test.go` | CLI 経由で不正な TSV が `err` を返すこと |
| `go test ./...` 全体 | 他のテストが変わらず通ること |

### 手動

`go build -o /tmp/hasher .` でビルドし、作業用ディレクトリで実行する。

1. `printf '/a\ta\t123\n' > bad.tsv; hasher duplicate -s bad.tsv ./dir; echo $?` → `Error: bad.tsv:1: invalid format : [/a a 123]` が 1 行だけ出て `1`。`panic` が出ないこと
2. 列 3 を `X` にした行、列 4 を `sha1:zz` にした行、列 4 から `sha1:` を外した行でも、それぞれ `Error: {パス}:1: ...` で `1`
3. 正しい行・3 列の行・正しい行の 3 行の TSV → `Error: {パス}:2: invalid format : ...` で `1`。標準出力に照合結果が**出ない**こと（途中まで照合しない）
4. 1 行目 5 列・2 行目 4 列の TSV → エラーも警告も出ず、2 行とも照合結果に出て `0`
5. **変わらないこと**: `hasher list-hash ./dir > ok.tsv; hasher duplicate -s ok.tsv ./dir; echo $?` → 今の `main` のバイナリと出力が一致し、`0`。`-t ok.tsv`、`-e`、`-m`、`-0` でも一致すること
6. **変わらないこと**: `md5:` の行を含む TSV → `Error: {パス}:1: unknown algorithm : [...]` で `1`（位置が付く以外は今と同じ）

## 見送った案

| 案 | 見送った理由 |
| --- | --- |
| 不正な行を警告して読み飛ばす（Issue の案の 1 つ目） | ユーザーの判断で見送り。照合結果から黙って行が消え、`-m` の結果を信用できなくなる（決定 1） |
| `Put` に nil ガードを入れて panic だけ止める | 最小の差分だが、不正な行が黙って消える点で読み飛ばし案と同じ問題があり、原因も残る（決定 8） |
| 列数の固定は今回直さず、新しい課題番号で記録だけする | 同じ関数の同じループで、B5 と同じ「不正な行の扱い」の話。決定 1 で失敗させるようにすると、固定が残っていれば 1 行目が 5 列の TSV が正しい 2 行目で**失敗**するようになり、症状が悪化する |
| 行番号を自前のカウンタで数える | コメント行・複数行にまたがる引用フィールドとずれる（決定 10） |

## 実装後に更新する文書

| 文書 | 該当箇所 | すること |
| --- | --- | --- |
| `docs/specs/fmt.md` | `SPEC-FMT-001` の「読み込み時の扱い」 | 不正な行で読み込み全体が失敗すること、列数は行ごとに見ること、5 列目以降は無視することを書く |
| `docs/specs/cli.md` | `SPEC-CLI-105` の「TSV のアルゴリズム」「終了コード」 | 「TSV の不正な行」に改め、メッセージ書式に位置を足す |
| `docs/architecture/known-issues.md` | 第 11 節「動作に影響するもの」の B5 の行 | 削除する（番号は再利用しない） |
| `docs/architecture/core.md` | `HashStore` の節 | 不正な行も失敗にする理由を 1 文足す |
| `docs/architecture/testing.md` | 「各テストファイル」の表と「検証されていない領域」 | `hashstore_test.go` の説明に不正な行を足し、`cmd/duplicate_test.go` の行を足す。未検証領域から B5 の行を消し、CLI 層の行の `duplicate` に「不正な TSV の 1 件を除く」と添える。「B4・B5・B11 が…」の文から B5 を外し、B5 も修正と同時にテストを足したと書く |
| `CLAUDE.md` | Design Documents 節の「B1 and B12 are fixed」 | 「B1, B5 and B12」にする |
| `CLAUDE.md` | Known pitfalls の「TSV loading is not backward compatible」 | 行番号 `hashstore.go:117-120` を実装後の位置に直す |
| `SPECS.md` / `ARCHITECTURE.md`（本体） | — | 更新不要（既存の分割先に書くだけで、目次は変わらない） |

### `SPECS.md` の下書き

#### `docs/specs/fmt.md` — `SPEC-FMT-001` の「読み込み時の扱い」を置き換える

```markdown
読み込み時の扱い:

- `#` で始まる行はコメントとして無視される。
- 引用符は緩く解釈されるため、`"` を含むパスでもそのまま読める。
- 列数は行ごとに判定する。1 行目の列数は他の行に影響しない。
- 5 列目以降は無視される。
- 次のいずれかに当たる行が 1 つでもあると、読み込み全体が失敗する（`SPEC-CLI-105`）。その行より後は読まない。
  - 列が 4 個未満
  - 列 3 が10進整数でない
  - 列 4 に `:` が無い
  - 列 4 のアルゴリズムが、選んだアルゴリズムと違う
  - 列 4 のアルゴリズムが未知の名前
  - 列 4 の16進が解釈できない
```

#### `docs/specs/cli.md` — `SPEC-CLI-105` の「TSV のアルゴリズム」と「終了コード」を置き換える

```markdown
**TSV の不正な行** — 渡した TSV に `SPEC-FMT-001` の不正な行があると、照合を始めずに次の 1 行を出して終了コード 1 で終える。`{行番号}` はコメント行も数えた、ファイル先頭からの行番号。

    Error: {TSVのパス}:{行番号}: {理由} : {行}

| 理由 | 行の状態 |
| --- | --- |
| `invalid format` | 列が 4 個未満 |
| `failed to parse modTime` | 列 3 が10進整数でない |
| `invalid hash value format` | 列 4 に `:` が無い |
| `algorithm mismatch` | 列 4 のアルゴリズムが `-a`（`SPEC-FMT-004`）で選んだものと違う |
| `unknown algorithm` | 列 4 のアルゴリズムが未知の名前 |
| `failed to parse tsv` | 列 4 の16進が解釈できない |

引用符の不整合など TSV として読めない場合は `Error: {TSVのパス}: {理由}` になる。

**終了コード** — 重複の有無に関わらず 0。ハッシュデータの読み込みに失敗した場合（不正な行を含む）のみ 1。
```

### `ARCHITECTURE.md` の下書き

#### `docs/architecture/core.md` — `HashStore` の節の第 2 段落の後に足す

```markdown
TSV の不正な行（`SPEC-FMT-001`）は、読み飛ばさずに読み込み全体を失敗させる。読み飛ばすとその行のファイルが照合から黙って消え、`duplicate -m` が「欠けているものは無い」と誤って答えるため。アルゴリズムの不一致を失敗にしているのと同じ理由である。`csv.Reader` の `FieldsPerRecord` は `-1`（列数を固定しない）にしてあり、列数は `parseHashLine` が行ごとに見る。既定の 0 では 1 行目の列数が以降の全行に要求され、1 行目が 5 列の TSV で正しい 4 列の行が弾かれていた。
```
