## 6. 公開ライブラリインタフェース

### `SPEC-LIB-001` — `hashcore` パッケージ

ハッシュ計算と拡張属性の読み書きは、CLI とは別に **Go のパッケージとして外部アプリケーションへ公開する**。

```
import "github.com/little-forest/hasher/hashcore"
```

モジュールパスは `github.com/little-forest/hasher`、パッケージパスは `.../hashcore`。単一モジュール構成のため、バージョンはリポジトリのタグ（`vX.Y.Z`）と一致する。

**必要な Go バージョン** — `go.mod` が宣言する `go 1.26` 以上。

**外部依存** — `github.com/pkg/xattr` の 1 本のみ（推移的に `golang.org/x/sys`）。色付けや進捗表示のライブラリは利用側に持ち込まれない。サブパッケージ `hashcore/imohash` は、これに加えて `github.com/kalafut/imohash` と `github.com/twmb/murmur3` に依存する。

**公開範囲**

| 種別 | 識別子 |
| --- | --- |
| ハッシュ値 | `Hash`（`Path` / `Alg` / `Value` / `ModTime`）、`NewHash`、`NewHashFromString`、`String()`、`Tsv()`、`Json()`、`HasSameHashValue()` |
| アルゴリズム | `HashAlg`（`AlgName` / `AttrName` / `Alg`）、`HashAlg.Available()`、`NewDefaultHashAlg`、`NewHashAlg`、`NewHashAlgFromString`、`FileHasher`、`RegisterFileHasher` |
| ハッシュ計算 | `CalcHash`、`GetHash`、`UpdateHashStrictly` |
| 拡張属性 | `GetXattr`、`SetXattr`、`RemoveXattr`、`ClearXattr`、`Xattr_prefix` / `Xattr_size` / `Xattr_modifiedTime` / `Xattr_hashCheckedTime` |
| 失敗の区別 | `UpdateError`、`NewUpdateError` |
| ファイル種別 | `FileType`（`Unknown` / `RegularFile` / `Directory` / `SymbolicLink`）、`CheckFileType`、`OpenFile`、`IsDirectory`、`IsSymbolicLink`、`EnsureDirectory`、`EnsureRegularFile` |

書き込む属性の名前・値・キャッシュ判定は CLI と完全に同一（`SPEC-XATTR-001`〜`006`）。ライブラリが書いた属性を `hasher` コマンドがそのまま読み、逆も成り立つ。

- `GetHash` は、`user.hasher.{アルゴリズム}` が未設定なら `(nil, nil)` を返す。値が 16 進文字列として解釈できない場合は `(nil, error)` を返す（`encoding/hex` のエラーをラップする）。
- `UpdateHashStrictly` は、保存されているハッシュ値が 16 進文字列として解釈できない場合はキャッシュが無いものとして再計算し、上書きする（`SPEC-XATTR-005`）。

**公開範囲に含まれないもの** — `internal/` 配下（ワーカープール、`ListHash`、`HashStore`、ディレクトリ差分、色・マーク・進捗表示、ディレクトリ走査）は Go の `internal` 規則により外部からインポートできず、**互換性の対象外**。警告を stderr に出す `UpdateHash`（`UpdateHashStrictly` の非厳格版）もこちら側にあり、公開されない。

**画面出力を伴わない** — 公開範囲の関数は標準出力・標準エラーに何も書かない。属性の書き込みに失敗した場合は `UpdateError` を返すだけで、警告表示は行わない。

**ハッシュアルゴリズムの登録** — `sha1` 以外の実装は、利用側がブランクインポートで登録する。

- `sha1` は `hashcore` が登録済みで、利用側の import は要らない。
- `sha256` / `sha512` は `_ "crypto/sha256"` / `_ "crypto/sha512"` を import する。無いと `CalcHash` が `no implementation` を返す。
- `imohash` は `_ "github.com/little-forest/hasher/hashcore/imohash"` を import する。無いと `NewHashAlgFromString("imohash")` が `nil` を返す。
- `imohash` を import したときだけ、`github.com/kalafut/imohash` と `github.com/twmb/murmur3` が依存に加わる。`hashcore` 本体の外部依存は `pkg/xattr` 1 本のまま。
- `RegisterFileHasher` で、`crypto.Hash` で表せない実装を名前で登録できる。同じ名前を 2 回登録すると panic する。
- `sha1` / `sha256` / `sha512` の名前で `RegisterFileHasher` を呼ぶと panic する。

> ⚠️ **既知の不具合（B18）**: `Hash.Json()` は値をエスケープせずに埋め込むため、パスに `"` や `\` が含まれると壊れた JSON を返す。公開 API に載っている以上、安定版のタグを打つ前に対処が必要。

---
