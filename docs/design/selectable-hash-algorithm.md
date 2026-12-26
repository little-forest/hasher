---
title: ハッシュアルゴリズムを選べるようにし、imohash による部分ハッシュを加える
created: 2026-12-26
updated: 2026-12-26
status: 実装済み
---

対象ブランチ: `feat/selectable-hash-algorithm`

# 要求

````text
ハッシュアルゴリズムの選択肢追加。https://github.com/kalafut/imohash を使った部分ハッシュを選択できるようにしたい
````

# 設計: ハッシュアルゴリズムの選択と imohash の追加

## 目的

CLI の全サブコマンドで、グローバルフラグ `--algorithm` / `-a` を使ってハッシュアルゴリズムを選べるようにする。選べる値は `sha1`（既定）、`sha256`、`sha512`、`imohash` の 4 つ。巨大なファイルが多いツリーでも、`imohash` を選べば先頭・中央・末尾の一部だけを読んでハッシュを出せる。

**フラグを指定しないときの振る舞いは、出力も属性も一切変えない。** sha1 だけを使っているユーザーから見て何も変わらないことを、この設計の前提にする。

## 現状（出発点）

### 読んだ既存設計文書

| 文書 | 読んだ範囲 | 今回の設計を縛る点 |
| --- | --- | --- |
| `SPECS.md` | 全文（分割されていない） | `SPEC-FMT-004`（アルゴリズム名の表記と「CLI フラグは存在しない」）が出発点で、今回これを改訂する。`SPEC-XATTR-001`（属性名はアルゴリズムごとに分かれ、併存できる）と `SPEC-XATTR-005`（`size` / `mtime` はアルゴリズムに依らず共有）の組み合わせが、後述の「古いハッシュが有効と判定される」問題を生む。`SPEC-LIB-001`（`hashcore` の外部依存は `pkg/xattr` 1 本、公開範囲の一覧）は依存を増やす置き場所を縛る。`SPEC-CLI-001`（グローバルフラグの一覧）と `SPEC-CLI-002`（終了コード）は新しいフラグの形を縛る |
| `ARCHITECTURE.md` | 全文（分割されていない） | 第 3 節 `HashAlg`（属性名をアルゴリズム名から動的に作るので、属性名の表は増やさなくてよい）。第 4 節（属性の書き込み順は hash → htime → size → mtime で、途中で失敗しても自動で修復される）。第 5 節（`clear` が削除範囲をプレフィックスで決める）。第 1 節（`hashcore` は `internal/*` を import しない） |
| `docs/design/go-cli-alignment.md` | アルゴリズムに触れている箇所 | 「ハッシュアルゴリズムの選択（sha1 固定）」を、要求の外として見送っている（308 行目）。今回はその見送りを解く要求にあたる |

この要求は既存項目（`SPEC-FMT-004`）の改訂と、新しい振る舞い（フラグと `imohash`）の追加の両方を含む。

### コードの配線

**アルゴリズムは `HashAlg` 1 つに閉じている。** `hashcore/hashalg.go` の `HashAlg` は `crypto.Hash` に名前と属性名を添えた構造体で、計算は `hashcore/hasher.go:97` の `CalcHash` が次のように行う。

```go
if !hashAlg.Alg.Available() { return nil, fmt.Errorf("no implementation") }
hash := hashAlg.Alg.New()
io.CopyBuffer(hash, r, make([]byte, hashBufSize))
```

`HashAlg.Alg` を使うのは、この 2 行（`Available` と `New`）とテストの `&alg.Alg`（ダミーファイルの期待値を計算するため）だけ。`AlgName` は `Hash.Tsv()` / `Hash.Json()` が使い、`AttrName` は xattr の読み書きが使う。

**アルゴリズムを生成している箇所**（すべて sha1 固定）:

| 場所 | 用途 |
| --- | --- |
| `cmd/calc.go:60` | `calc` |
| `cmd/update.go:47` | `update`（`-r` の有無とも） |
| `cmd/compare.go:60` | `compare` |
| `cmd/find.go:68` | `find` の 3 モード |
| `cmd/list_hash.go:52`, `:86` | `list-hash`（`:86` は引数の `alg` を使わず、改めて生成している） |
| `cmd/show.go:45`, `:115` | `show`（`:115` は再帰時に引数を使わず、改めて生成している） |
| `cmd/duplicate.go:105` | `duplicate` |
| `internal/hasher/dirdiff.go:183` | `DirDiffRecursively` が内部で生成していて、`cmd/dirdiff.go` から渡す経路が無い |
| `internal/hasher/hashstore.go:121` | TSV の列 4 から `NewHashAlgFromString` で復元する。未知の名前なら `nil` が入る |

**`crypto` の実装は 2 か所で登録している。** `main.go:20` と `hashcore/hashalg.go:20` の両方が `crypto/sha1` をブランクインポートしている。`sha256` / `sha512` はどこも import していないので、`NewHashAlgFromString("sha256")` で作った `HashAlg` で `CalcHash` を呼ぶと `no implementation` になる。

**`HashStore` は16進文字列だけをキーにする**（`internal/hasher/hashstore.go`）。アルゴリズムが違っても、16進が一致すれば同じキーに入る。

**共有属性の問題。** `UpdateHashStrictly`（`hashcore/hasher.go:30`）は、選んだアルゴリズムの属性と共有の `size` / `mtime` だけを見て判定し、書き込む。sha1 と imohash の両方を持つファイルが変更され、imohash だけで `update` すると、新しい `size` / `mtime` が書かれる。その後に sha1 で読むと、古い sha1 の値が「有効」と判定されて返る。今は CLI から sha1 以外を選べないので表に出ていないが、今回の変更で起こり得るようになる。

### imohash の性質（github.com/kalafut/imohash v1.1.1、MIT）

- 128KiB 未満のファイルはファイル全体を読み、MurmurHash3（128bit）でハッシュする。それ以上のファイルは、先頭・中央・末尾の 16KiB ずつを読む。
- 出力は 16 バイトで、先頭バイトにファイルサイズを uvarint で上書きする。このため、サイズが違うファイルは必ず別のハッシュになる。
- `hash.Hash` を実装していない（`Write` が無い）。入口は `SumFile(name)` / `SumSectionReader(*io.SectionReader)` / `Sum([]byte)` で、ランダムアクセスを要する。
- 1 つのインスタンスを並行に使うのは安全でない（呼び出しのたびに内部の hasher を `Reset` するため）。
- 依存は `github.com/twmb/murmur3` の 1 本。
- README は、ファイルの検証・改ざん監視・暗号用途には向かないと明言している。標本の外側だけの変更は検出できない。

### 既にあって使えるもの

- `HashAlg` が属性名をアルゴリズム名から動的に作る仕組み（ARCHITECTURE 第 3 節）。`imohash` を足しても、属性名 `user.hasher.imohash` は自動で決まる。
- `NewHashAlgFromString`。名前から `HashAlg` を引く入口が既に公開 API にあり、フラグの値の解釈にそのまま使える。
- `crypto` のブランクインポートで実装を登録する Go の慣例。SPEC-LIB-001 は既にこの方式を利用側の責任として説明している。imohash も同じ形で登録すれば、説明の筋が揃う。
- `ClearXattr`（`hashcore/xattr.go:41`）が属性を列挙し、プレフィックスで絞り込んで削除している。他のアルゴリズムの属性を消す処理は、同じ列挙の方法で書ける。
- cobra の永続フラグ（`cmd/root.go` の `-v` / `-r`）。`--algorithm` も同じ場所に置ける。

## 決定

| # | 論点 | 決定 | 理由 |
| --- | --- | --- | --- |
| 1 | 選ぶ手段 | グローバルな永続フラグ `--algorithm` / `-a`（string）。全サブコマンドが受け付け、ハッシュを扱うコマンドはすべてこのフラグに従う | ユーザー確認済み。キャッシュを作るコマンドと読むコマンドで指定がずれないよう、1 か所で決める。`-a` はどのサブコマンドのショートフラグとも衝突しない（既存は `0 d e f m n o r s t u v`） |
| 2 | 選べる値 | `sha1`（既定）/ `sha256` / `sha512` / `imohash` | ユーザー確認済み。sha256 / sha512 は名前の解釈が既にあり（`NewHashAlgFromString`）、足りないのは実装の登録だけ |
| 3 | 既定値 | `sha1` のまま | 既定を変えると、既存のキャッシュ（`user.hasher.sha1`）がすべて使われなくなり、TSV の列 4 も変わる。目的の「フラグなしでは何も変えない」に反する |
| 4 | 不正な値 | どの処理より前に `Error: unknown algorithm "<値>" (choose from sha1, sha256, sha512, imohash)` を出して終了コード 1 | `SPEC-CLI-002` の失敗の経路（error を返すと cobra が `Error:` を出す）に乗せる。ルートの `PersistentPreRunE` で検証すれば、`compare` / `dirdiff`（`SilenceErrors` を持つ）も含めた全コマンドで、同じ形の 1 か所の処理になる。`compare` / `dirdiff` については後述の変更点 6 |
| 5 | imohash の名前 | `imohash`。属性名は `user.hasher.imohash`、TSV の列 4 は `imohash:<32桁の16進>` | `SPEC-FMT-004` の表記規則（小文字、ハイフン無し）に合い、ライブラリ名そのままで出どころが分かる |
| 6 | imohash のパラメータ | ライブラリの既定値（標本 16KiB、閾値 128KiB）に固定し、変える手段は設けない | パラメータが変わるとハッシュ値も変わる。可変にすると、値が同じ名前 `imohash` のまま食い違うか、名前にパラメータを埋める必要が出る。既定値は `algorithm.md` に書かれた値で、他の imohash 実装とも突き合わせられる |
| 7 | imohash 実装の置き場所 | サブパッケージ `hashcore/imohash` に置く。ブランクインポートすると、`init` で `hashcore` に登録される | ユーザー確認済み。`hashcore` 本体の依存を `pkg/xattr` 1 本に保つ（`SPEC-LIB-001`）。使う人だけが imohash と murmur3 を引き込む。`crypto/sha256` と同じ使い方になる |
| 8 | `hashcore` に足す登録の形 | `crypto.Hash` で表せない実装を名前で登録する関数 `RegisterFileHasher` を足す。`HashAlg` の既存の公開フィールド（`AlgName` / `AttrName` / `Alg`）と既存の関数のシグネチャは変えず、非公開フィールドを足すだけにする | 公開 API の破壊的変更を避ける（CLAUDE.md）。テストの `&alg.Alg` を含め、`HashAlg.Alg` に依存する利用側のコードがそのまま動く。登録制にすれば、`hashcore` が `hashcore/imohash` を import しなくて済み、循環も起きない |
| 9 | 登録する関数の形 | `func(r io.ReaderAt, size int64) ([]byte, error)` | imohash はランダムアクセスを要する（`*io.SectionReader`）。`*os.File` は `io.ReaderAt` を満たすので、`CalcHash` が既に開いているファイルをそのまま渡せる。呼び出しのたびに新しいインスタンスを作れば、並行に使っても安全 |
| 10 | 共有属性の問題の防ぎ方 | ハッシュを書き込むとき、記録済みの `size` / `mtime` が今のファイルと一致していなければ、**他のアルゴリズムのハッシュ属性を先に削除する** | ユーザー確認済み。属性名を増やさずに、古いハッシュが有効と判定される事態を防げる。`size` / `mtime` が一致しているなら、他のアルゴリズムの値は同じ判定基準（`SPEC-XATTR-005`）でまだ有効なので消さない。`--force-update` で内容が変わっていないときに、有効な sha1 まで失わずに済む |
| 11 | 「他のアルゴリズムのハッシュ属性」の範囲 | `user.hasher.` で始まり、`size` / `mtime` / `htime` のどれでもない属性すべて | 登録されているアルゴリズムの一覧と突き合わせると、このビルドが知らない名前（将来のアルゴリズムや、利用側が登録した名前）の属性が古いまま残る。`clear` がプレフィックスで決めている（ARCHITECTURE 第 5 節）のと同じ考え方 |
| 12 | 削除の順序 | 他のアルゴリズムの属性を削除 → hash → htime → size → mtime。削除に失敗したら `UpdateError` を返し、それ以降は書かない | ARCHITECTURE 第 4 節の不変条件を保つ。`size` / `mtime` は最後に書くので、途中で失敗しても古い `size` / `mtime` が残る。次の実行では全アルゴリズムが「変更あり」と判定され、再計算される |
| 13 | 決定 10 の適用範囲 | 公開 API の `UpdateHashStrictly` で行う。CLI もライブラリも同じ振る舞いになる | `SPEC-LIB-001` は「書き込む属性・キャッシュ判定は CLI と完全に同一」と約束している |
| 14 | `compare` / `dirdiff` で imohash を選んだとき | 禁止せず、警告も出さない。SPECS に限界として書く | 決定 1 で、全コマンドが同じフラグに従う形を採った。明示的に選んだときだけ起きることで、標本の外側の違いを見落とすのは imohash の性質そのもの |
| 15 | `duplicate` に渡した TSV のアルゴリズムが選んだものと違うとき | エラーにする（`algorithm mismatch : <行>`、終了コード 1）。TSV に未知のアルゴリズム名があるときもエラーにする | 黙って読むと「1 件も一致しない」結果になり、`-m` では全件が「存在しない」と表示されて誤解を招く。未知の名前は、今は `nil` の `HashAlg` を持つ `Hash` が作られ、後で `AlgName` を参照したところで panic しうる |
| 16 | `HashStore` のキー | `{アルゴリズム名}:{16進}`（TSV の列 4 と同じ表記）にする | 決定 15 で入口では揃えるが、ディレクトリと TSV を混ぜて読む経路もある。キーにアルゴリズムを含めれば、16進がたまたま一致しても別アルゴリズム同士が一致したことにならない。`HashStore` は `internal` なので、互換性を気にせず変えられる |
| 17 | `show` の `HashValue` 列 | 選んだアルゴリズムの属性を表示する。ヘッダ文字列は変えない | ヘッダを変えると、フラグを指定しない `show` の出力が変わる（決定 3 と同じ理由） |
| 18 | `crypto` の実装を登録する場所 | `sha256` / `sha512` と `hashcore/imohash` のブランクインポートを `cmd` パッケージに置く | `cmd` のテストは `main` を通らずに `rootCmd` を直接動かす。`main.go` に置くと、テストで `-a sha256` を試せない |

## 変更点

### 1. `hashcore/hashalg.go` ─ 名前で実装を登録できるようにする（決定 7〜9）

```go
// 追加する公開 API
type FileHasher func(r io.ReaderAt, size int64) ([]byte, error)

func RegisterFileHasher(name string, newFn func() FileHasher)  // 同名の二重登録は panic（crypto.RegisterHash と同じ扱い）

func (a *HashAlg) Available() bool  // crypto: a.Alg.Available()、登録制: 登録済みか

// HashAlg に非公開フィールドを足す
type HashAlg struct {
    AlgName  string
    AttrName string
    Alg      crypto.Hash   // 登録制のアルゴリズムでは 0
    fileHasher func() FileHasher  // 非公開
}
```

- `NewHashAlgFromString` は `sha1` / `sha256` / `sha512` を今のまま扱い、それ以外の名前は登録表から引く。表にも無ければ、今と同じく `nil` を返す。
- 登録されていない名前（`imohash` を import していない利用側での `"imohash"`）は `nil` になる。
- 登録済みのアルゴリズム名の一覧を返す公開関数は**足さない**。CLI が出す選択肢の一覧は `cmd` 側の定数で持つ（決定 4 の文言を固定するため）。

### 2. `hashcore/hasher.go` ─ 計算と書き込み（決定 9〜13）

- `CalcHash`: `hashAlg.Available()` で判定する。登録制なら、開いたファイルと `Stat` のサイズを `FileHasher` に渡す。`crypto` の経路は今のまま。
- `UpdateHashStrictly`: 再計算して書き込む直前に、記録済みの `size` / `mtime` を今の値と比べる。一致しないか未記録なら、他のアルゴリズムのハッシュ属性を削除する（決定 11・12）。キャッシュがヒットした経路（htime だけ更新）は何も変えない。
- 属性を列挙する非公開の補助関数を `hashcore/xattr.go` に足し、`ClearXattr` と共有する。

### 3. `hashcore/imohash/imohash.go`（新規）─ imohash の登録（決定 5〜7）

```go
package imohash
func init() {
    hashcore.RegisterFileHasher("imohash", func() hashcore.FileHasher {
        return func(r io.ReaderAt, size int64) ([]byte, error) {
            sum, err := imohash.New().SumSectionReader(io.NewSectionReader(r, 0, size))
            return sum[:], err
        }
    })
}
```

- `go.mod` に `github.com/kalafut/imohash v1.1.1` を足す（推移的に `github.com/twmb/murmur3`）。

### 4. `cmd/root.go` と `cmd/algorithm.go`（新規）─ フラグ（決定 1〜4、18）

- 永続フラグ `--algorithm` / `-a`（既定 `sha1`、説明 `hash algorithm (sha1, sha256, sha512, imohash)`）。
- `PersistentPreRunE` で値を `hashcore.NewHashAlgFromString` に通し、`nil` なら決定 4 のエラーを返す。結果はパッケージ変数 `hashAlg` に入れる。
- `cmd/algorithm.go` に、選択肢の一覧の定数と、`crypto/sha256`・`crypto/sha512`・`hashcore/imohash` のブランクインポートを置く。

### 5. 各サブコマンド ─ `NewDefaultHashAlg()` を選んだ `hashAlg` に置き換える

`calc` / `update` / `compare` / `find` / `list-hash`（`:52` と `:86`）/ `show`（`:45` と `:115`）/ `duplicate`。`list_hash.go:86` と `show.go:115` は、引数で受け取った `alg` を使うように直す（今は改めて生成していて、選んだ値が届かない）。

### 6. `compare` / `dirdiff` の `SilenceErrors`（決定 4）

両コマンドは `SilenceErrors: true` を持つので、ルートの `PersistentPreRunE` が返したエラーは表示されない。決定 4 のエラーを両コマンドでも出すため、検証の関数は `printErr`（`cmd/errors.go`）で自分でエラーを表示し、`errSilent` を返す。`compare` / `dirdiff` の引数エラーで今やっていることと同じ形。`dirdiff` の `exactArgsOrSilent` は `PersistentPreRunE` より前に走るので、引数の個数の検証が先になる。

### 7. `internal/hasher/dirdiff.go` ─ アルゴリズムを外から受け取る

`DirDiffRecursively(baseDir, targetDir string)` に `alg *hashcore.HashAlg` を足す。`cmd/dirdiff.go` から渡す。

### 8. `internal/hasher/hashstore.go` ─ キーと TSV の検証（決定 15・16）

- `Put` / `Get` のキーを `{アルゴリズム名}:{16進}` にする。`cmd/duplicate.go` の `target.Get(hash.String())` も合わせる。
- `LoadHashData` に `alg *hashcore.HashAlg` を足す。列 4 のアルゴリズム名が未知なら `unknown algorithm`、選んだものと違えば `algorithm mismatch` のエラーにする。

## 触らないもの

| 触らないもの | 理由 |
| --- | --- |
| 既定のアルゴリズム（sha1）と、フラグなしの出力 | 決定 3 |
| `HashAlg` の既存の公開フィールドと、既存関数のシグネチャ | 決定 8。下流のビルドを壊さない |
| `size` / `mtime` を共有する属性の形（`SPEC-XATTR-002` / `003`） | 決定 10 で問題を防げるので、xattr の公開インタフェースを変える必要が無い |
| `clear` | プレフィックスで削除するので、`user.hasher.imohash` も既に対象に入る（`SPEC-XATTR-006`） |
| imohash のパラメータ | 決定 6 |
| ワーカー数の固定（B14）、走査の分裂（ARCHITECTURE 第 10 節） | 要求と無関係。imohash を選ぶと I/O が減るぶん並列化の効果は変わるが、それは別の課題 |
| `cmd/calc.go` の未使用の定数 `DefaultHashAlgorithm` | 触りたくなるが、今回の振る舞いとは関係しない。消すのは別の整理で行う |
| `main.go` の `crypto/sha1` のブランクインポート | `hashcore` 側にもあるので重複だが、害は無い。シグナル処理と同じファイルなので、今回は触れない |
| `Hash.Json()` のエスケープ（B18） | 別の不具合。今回の変更で悪化しない |
| `show` のヘッダ文字列 | 決定 17 |

## フェーズ

| | 内容 | これだけで何が変わるか |
| --- | --- | --- |
| **P1** | 変更点 1〜3。`hashcore` の登録 API、`Available`、他アルゴリズムの属性の削除、`hashcore/imohash`、そのテスト | ライブラリの利用者が `_ ".../hashcore/imohash"` を import して `NewHashAlgFromString("imohash")` を使える。複数のアルゴリズムを混ぜても、古いハッシュが有効と判定されなくなる。CLI の振る舞いは変わらない（CLI はまだ sha1 しか使わないので、削除の対象になる属性が無い） |
| **P2** | 変更点 4〜7。`--algorithm` フラグ、全サブコマンドへの配線、`dirdiff` と `show` の固定生成の解消、sha256 / sha512 の登録 | CLI で `-a imohash` などを選べる。フラグを指定しなければ今と同じ |
| **P3** | 変更点 8。`HashStore` のキーと、TSV のアルゴリズムの検証 | `duplicate` で、アルゴリズムが違う TSV を渡すと黙って「一致なし」にならず、エラーで止まる。P2 だけでも各コマンドは動き、この誤用だけが残る |
| **やらない** | imohash のパラメータを変えられるようにする / アルゴリズムごとに `size` / `mtime` を持つ / imohash の並列化 | 決定 6・10、B14。今回の要求は「選べること」で、どれも要求の外 |

## 検証

### 自動

| 対象 | 確認すること |
| --- | --- |
| `hashcore/attrname_test.go` | `NewHashAlgFromString("imohash").AttrName == "user.hasher.imohash"`（imohash を import したテストで）。既存の sha1 / sha256 / sha512 の固定は**そのまま通る** |
| `hashcore`（`hashcore/imohash` を import しないテスト） | `NewHashAlgFromString("imohash")` が `nil`。登録しない利用側の振る舞い |
| `hashcore/imohash` | 128KiB 未満と以上のファイルで、`CalcHash` の値が `imohash.SumFile` と一致する。値が 16 バイト（32 桁の16進）である |
| `hashcore/imohash` | 中央・先頭・末尾の標本の外側の 1 バイトだけを変えた 1MiB のファイルで、値が変わらない（imohash の性質を固定し、SPECS の限界の記述の根拠にする） |
| `hashcore`（決定 10〜12） | sha1 と imohash の両方を持つファイルの内容を変え、imohash で `UpdateHashStrictly` すると、`user.hasher.sha1` が消えている。その後の sha1 での `UpdateHashStrictly` は再計算する（`changed == true`） |
| `hashcore`（決定 10） | 内容を変えずに `forceUpdate` で imohash を再計算しても、`user.hasher.sha1` が残る |
| `hashcore`（決定 11） | `user.hasher.unknownalg` のような未知の名前の属性も、内容の変更後に削除される。`size` / `mtime` / `htime` と、`user.hasher` 以外の属性は残る |
| `hashcore`（**変わらないこと**） | sha1 だけを使う既存の `UpdateHashStrictly` のテストと `CalcHash` のテストが、変更なしで通る |
| `cmd`（P2） | `-a` を指定しない `calc` の出力が、今の sha1 の値と同じ。`-a imohash calc` が 32 桁の16進を出す。`-a sha256` が 64 桁を出す |
| `cmd`（P2） | `-a md5 calc` が `Error: unknown algorithm "md5" ...` を出して error を返す。`compare` と `dirdiff` でも同じ 1 行が出る（`SilenceErrors` の経路） |
| `cmd`（P2） | `-a imohash update` の後、そのファイルに `user.hasher.imohash` があり、`user.hasher.sha1` は書かれていない |
| `internal/hasher`（P3） | sha1 の TSV を imohash で `LoadHashData` すると `algorithm mismatch`。列 4 が `md5:...` なら `unknown algorithm`。sha1 の TSV を sha1 で読むのは今どおり通る |
| 依存 | `go list -deps ./hashcore` に `imohash` / `murmur3` が現れない。`go list -deps ./hashcore/imohash` には現れる |

xattr に対応しないファイルシステムでは属性のテストが失敗しうる（ARCHITECTURE 第 12 節）。決定 10〜12 のテストは、属性の書き込みに失敗したら `t.Skip` する。

### 手動

1. `go build -o /tmp/hasher .`
2. 1MiB 以上のファイル `big.bin` を用意し、`/tmp/hasher calc big.bin` と `/tmp/hasher -a imohash calc big.bin` を実行する。前者は 40 桁、後者は 32 桁の値が出る。
3. `/tmp/hasher update big.bin` と `/tmp/hasher -a imohash update big.bin` を実行し、`xattr -l big.bin` で `user.hasher.sha1` と `user.hasher.imohash` が両方あることを確かめる。
4. `big.bin` に 1 バイト追記し、`/tmp/hasher -a imohash update big.bin` を実行する。`xattr -l big.bin` で `user.hasher.sha1` が消え、`user.hasher.imohash` の値が変わっている。
5. `/tmp/hasher update -v big.bin` が `*`（再計算）付きで表示する。古い sha1 が返らない。
6. `/tmp/hasher -a imohash list-hash -u ./dir > imo.tsv` の列 4 が `imohash:` で始まる。`/tmp/hasher duplicate -s imo.tsv ./dir` は `algorithm mismatch` で終了コード 1、`/tmp/hasher -a imohash duplicate -s imo.tsv ./dir` は通る。
7. `/tmp/hasher -a md5 version` が `Error: unknown algorithm "md5" ...` で終了コード 1。
8. フラグなしで `show` / `dirdiff` / `find -e` の出力が、変更前のビルドの出力と一致する（変更前のバイナリと diff を取る）。

## 見送った案

| 案 | 見送った理由 |
| --- | --- |
| サブコマンドごとにフラグを足す | 作る側（`update`）と読む側（`find` / `show` / `duplicate`）で指定がずれやすい。ユーザー確認で、グローバルフラグを選んだ |
| 環境変数 `HASHER_ALGORITHM` で既定を変えられるようにする | 同じコマンドでも、環境によって結果が変わる。要求は「選べること」で、既定を変える手段までは求めていない |
| `compare` / `dirdiff` では imohash を禁止する | ユーザー確認で、全コマンドが同じフラグに従う形を選んだ。明示的に選んだ人の判断を妨げる理由が弱い |
| アルゴリズムごとに `user.hasher.<alg>.size` / `.mtime` を持つ | 完全に独立して併存できるが、xattr の公開インタフェース（`SPEC-XATTR-002` / `003`）が変わり、既存のキャッシュとの互換処理が要る。ユーザー確認で「他を消す」を選んだ |
| 共有属性の問題を、制約として受け入れる | アルゴリズムを混ぜると誤ったキャッシュが黙って返る。キャッシュが正しいことが、このツールの前提になっている |
| imohash を `hashcore` 本体に入れる | `hashcore` を使う全員の依存に imohash と murmur3 が加わり、`SPEC-LIB-001` の「依存 1 本」が崩れる。ユーザー確認でサブパッケージを選んだ |
| `HashAlg.Alg` を `crypto.Hash` からインタフェースに置き換える | 型としては素直だが、公開フィールドの型が変わり下流のビルドが壊れる（決定 8） |
| imohash を `hash.Hash` に見せかけるアダプタ（`Write` でファイル全体を溜める） | ファイル全体を読むことになり、部分ハッシュの意味が無くなる |
| imohash のパラメータを名前に埋めて可変にする（`imohash-16k-128k` など） | 要求に無い。既定値で足り、名前の規則（`SPEC-FMT-004`）も複雑になる |

## 実装後に更新する文書

| 文書 | 該当箇所 | すること |
| --- | --- | --- |
| `SPECS.md` | `SPEC-CLI-001` | グローバルフラグの表に `--algorithm` / `-a` を足す |
| `SPECS.md` | `SPEC-FMT-004` | 改訂する。4 つのアルゴリズムとフラグでの選び方、imohash の性質と限界 |
| `SPECS.md` | `SPEC-XATTR-005` | 改訂する。再計算時に他のアルゴリズムの属性を削除する手順を足す |
| `SPECS.md` | `SPEC-XATTR-001` | 「併存できる」に、内容が変わった時点で併存が解かれることを添える |
| `SPECS.md` | `SPEC-CLI-109` | `HashValue` 列の対応属性を「選んだアルゴリズムの属性」に改める |
| `SPECS.md` | `SPEC-CLI-105` / `SPEC-FMT-001` | TSV のアルゴリズムが選んだものと違うとき、未知のときのエラーを足す |
| `SPECS.md` | `SPEC-FMT-003` | 16進の桁数がアルゴリズムで変わる（imohash は 32 桁）ことを足す |
| `SPECS.md` | `SPEC-LIB-001` | 公開範囲に `FileHasher` / `RegisterFileHasher` / `HashAlg.Available` と `hashcore/imohash` を足す。「アルゴリズムの登録は利用側の責任」を改訂する（sha1 は `hashcore` が登録済みなので利用側の import は不要、という実態の訂正も含む） |
| `ARCHITECTURE.md` | 第 2 節 `hashcore/`、外部依存の表 | `hashcore/imohash` の行と、`kalafut/imohash` / `twmb/murmur3` の行を足す |
| `ARCHITECTURE.md` | 第 3 節 `HashAlg` | 登録制の経路と、`crypto.Hash` を残した理由を足す |
| `ARCHITECTURE.md` | 第 4 節 [5] | 書き込み順の先頭に「他のアルゴリズムの属性を削除」を足し、その順序の理由を書く |
| `ARCHITECTURE.md` | 第 1 節 | `main.go` の説明から「`crypto/sha1` で実装を登録」を、`cmd/algorithm.go` での登録に合わせて直す |
| `ARCHITECTURE.md` | 第 12 節 | 増えたテストを表に足す |
| `README.md` | Use as a library | `_ "crypto/sha1"` のコメントを直し、imohash を使う例を 1 つ足す。CLI の使い方に `-a` を足す |
| `CLAUDE.md` | Known pitfalls の「SHA-1 is the only usable algorithm」 | 削除する |
| `docs/design/go-cli-alignment.md` | 308 行目 | 触らない（当時の見送りの記録として残す） |

### `SPECS.md` の下書き

`SPECS.md` は、項目を `` `SPEC-XXX-nnn` — **見出し** `` の行と本文・表で立てている。この形に合わせる。

#### `SPEC-CLI-001` のグローバルフラグの表に足す行

```markdown
| `--algorithm` | `-a` | string | `sha1` | ハッシュアルゴリズム（`SPEC-FMT-004`） |
```

表の下の説明に足す文:

```markdown
`-a` はハッシュを扱う全サブコマンド（`calc` / `update` / `compare` / `dirdiff` / `duplicate` / `find` / `list-hash` / `show`）が解釈する。`clear` と `version` は値を使わないが、不正な値なら他と同じくエラーになる（`SPEC-FMT-004`）。
```

#### `SPEC-FMT-004` の改訂後

```markdown
### `SPEC-FMT-004` — ハッシュアルゴリズム

グローバルフラグ `--algorithm` / `-a`（`SPEC-CLI-001`）で選ぶ。

| アルゴリズム名 | 内容 | 16進の桁数 |
| --- | --- | --- |
| `sha1` | **既定**。SHA-1 | 40 |
| `sha256` | SHA-256 | 64 |
| `sha512` | SHA-512 | 128 |
| `imohash` | 部分ハッシュ（下記） | 32 |

それ以外の値を与えると、どの処理よりも前に次の 1 行を標準エラーに出して終了コード 1 で終える。

    Error: unknown algorithm "{値}" (choose from sha1, sha256, sha512, imohash)

アルゴリズム名の表記は、小文字でハイフンを含まない（`SHA-1` → `sha1`）。TSV の列 4 と拡張属性名（`SPEC-XATTR-001`）の両方でこの表記を使う。

**`imohash`** — [imohash](https://github.com/kalafut/imohash) の既定パラメータで計算する。

- 128KiB 未満のファイルは、内容全体から計算する。
- 128KiB 以上のファイルは、先頭・中央・末尾の 16KiB ずつだけを読んで計算する。
- ファイルサイズが値に含まれるため、サイズが違うファイルは必ず別の値になる。
- パラメータを変える手段は無い。
- 限界: 128KiB 以上のファイルで、3 つの標本の外側だけが違うファイルは同じ値になる。`compare` / `dirdiff` / `duplicate` はそれらを同一と判定する。内容の厳密な一致を確かめる用途には `sha1` 以上を使う。
```

#### `SPEC-XATTR-005` の改訂後

```markdown
### `SPEC-XATTR-005` — キャッシュ有効性の判定規則

ハッシュを再計算するかどうかは、次の順で決まる。

1. `--force-update` が指定されている → **再計算**
2. `user.hasher.{アルゴリズム}` が存在しない、または読み取れない → **再計算**
3. `user.hasher.size` の値が現在のファイルサイズと**一致しない** → **再計算**
4. `user.hasher.mtime` の値が現在の更新時刻（ナノ秒）と**一致しない** → **再計算**
5. 上記のいずれにも当たらない → **キャッシュヒット。`user.hasher.htime` のみ更新**し、保存済みのハッシュ値を使う

判定に使うのは**サイズと更新時刻だけ**である。したがって「サイズと更新時刻を保ったまま内容だけを書き換えた」ファイルは、変更が検出されずキャッシュ値が返る。厳密な検証が必要な場合は `--force-update` を使う。

`user.hasher.size` と `user.hasher.mtime` は**アルゴリズムに依らず共有される**。

**再計算して書き込むとき、他のアルゴリズムのハッシュ属性を削除することがある。**

- 削除するのは、記録済みの `user.hasher.size` / `user.hasher.mtime` が現在の値と一致しないとき（未記録のときを含む）。
- 一致しているとき（`--force-update` で内容を変えずに再計算したときなど）は削除しない。
- 削除の対象は、`user.hasher.` で始まり、`size` / `mtime` / `htime` のどれでもない属性すべて。
- 削除はハッシュ値の書き込みより前に行う。削除に失敗したら、それ以降の属性を書かない。
- 共有の `size` / `mtime` を更新すると、他のアルゴリズムの古い値が有効と判定されてしまうため。
```

#### `SPEC-XATTR-001` に足す文

```markdown
ただし、ファイルの内容が変わった後にいずれかのアルゴリズムで再計算すると、他のアルゴリズムの属性は削除される（`SPEC-XATTR-005`）。
```

#### `SPEC-CLI-109` の表の改訂

```markdown
| `HashValue` | ハッシュ値（16進） | `user.hasher.{選んだアルゴリズム}`（既定 `user.hasher.sha1`） |
```

#### `SPEC-CLI-105` に足す段落

```markdown
**TSV のアルゴリズム** — 渡した TSV の列 4 のアルゴリズムは、`-a`（`SPEC-FMT-004`）で選んだものと一致している必要がある。

- 一致しない行があると、`Error: algorithm mismatch : {行}` で終了コード 1。
- 未知のアルゴリズム名の行があると、`Error: unknown algorithm : {行}` で終了コード 1。
```

#### `SPEC-FMT-001` の「読み込み時の扱い」に足す行

```markdown
- 列 4 のアルゴリズムが、選んだアルゴリズムと違う行、または未知の名前の行はエラーとして報告される（`SPEC-CLI-105`）。
```

#### `SPEC-FMT-003` に足す文

```markdown
16進の桁数はアルゴリズムで決まる（`SPEC-FMT-004`）。
```

#### `SPEC-LIB-001` の改訂箇所

公開範囲の表の「アルゴリズム」行:

```markdown
| アルゴリズム | `HashAlg`（`AlgName` / `AttrName` / `Alg`）、`HashAlg.Available()`、`NewDefaultHashAlg`、`NewHashAlg`、`NewHashAlgFromString`、`FileHasher`、`RegisterFileHasher` |
```

「ハッシュアルゴリズムの登録は利用側の責任」の段落の改訂後:

```markdown
**ハッシュアルゴリズムの登録** — `sha1` 以外の実装は、利用側がブランクインポートで登録する。

- `sha1` は `hashcore` が登録済みで、利用側の import は要らない。
- `sha256` / `sha512` は `_ "crypto/sha256"` / `_ "crypto/sha512"` を import する。無いと `CalcHash` が `no implementation` を返す。
- `imohash` は `_ "github.com/little-forest/hasher/hashcore/imohash"` を import する。無いと `NewHashAlgFromString("imohash")` が `nil` を返す。
- `imohash` を import したときだけ、`github.com/kalafut/imohash` と `github.com/twmb/murmur3` が依存に加わる。`hashcore` 本体の外部依存は `pkg/xattr` 1 本のまま。
- `RegisterFileHasher` で、`crypto.Hash` で表せない実装を名前で登録できる。同じ名前を 2 回登録すると panic する。
```

「外部依存」の段落に足す文:

```markdown
サブパッケージ `hashcore/imohash` は、これに加えて `github.com/kalafut/imohash` と `github.com/twmb/murmur3` に依存する。
```

### `ARCHITECTURE.md` の下書き

第 3 節 `HashAlg` に足す段落:

```markdown
**`crypto.Hash` で表せない実装は、名前で登録する。** imohash はランダムアクセスで標本を読むため `hash.Hash`（ストリームへの `Write`）に乗らない。`HashAlg` は `Alg crypto.Hash` を公開フィールドとして残したまま、非公開の `fileHasher` を持ち、`CalcHash` はどちらかの経路で計算する。`Alg` をインタフェースに置き換えなかったのは、公開フィールドの型が変わると下流のビルドが壊れるため（`SPEC-LIB-001`）。

登録制にしたのは、imohash の実装を `hashcore/imohash` に分けて `hashcore` の依存を `pkg/xattr` 1 本に保つためである。`hashcore` は `hashcore/imohash` を知らず、`hashcore/imohash` の `init` が `RegisterFileHasher` を呼ぶ。`crypto/sha256` のブランクインポートと同じ構造で、利用側から見た手順も揃う。

`FileHasher` は呼び出しごとに生成する。imohash のインスタンスは呼び出しのたびに内部状態を `Reset` するので、共有すると並行実行で壊れるため。
```

第 4 節 [5] の図と説明の改訂:

```markdown
                          [5] 属性を書き込む
                                (他のアルゴリズムの属性を削除) → hash → htime → size → mtime の順
```

```markdown
**他のアルゴリズムの属性は、ハッシュより前に削除する。** `size` / `mtime` は全アルゴリズムで共有されるため、新しい値を書いた後に古い sha1 が残っていると、それが有効と判定される（`SPEC-XATTR-005`）。削除を最初に置き、失敗したら以降を書かないことで、`size` / `mtime` が古いまま残り、次の実行では全アルゴリズムが再計算される。上の「中途半端な状態が自動的に修復される」性質がそのまま保たれる。

削除の対象を登録済みのアルゴリズムの一覧ではなくプレフィックスで決めるのは、このビルドが知らない名前の属性（将来のアルゴリズム、利用側が登録した名前）を取り残さないため。第 5 節の `clear` と同じ考え方である。
```
