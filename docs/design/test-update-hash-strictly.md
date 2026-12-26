---
title: UpdateHashStrictly の未検証のケース（強制再計算・判定材料・htime・UpdateError・途中失敗）をテストで押さえる
created: 2026-12-26
updated: 2026-12-26
status: 実装済み
---

対象ブランチ: `test/update-hash-strictly-cases`

# 要求

````text
ghコマンドで GitHubの Issue #420 を参照して直して
````

参照先: https://github.com/little-forest/hasher/issues/420

`````text
test(hashcore): cover the remaining UpdateHashStrictly cases

## 概要

`hashcore.UpdateHashStrictly` は公開 API（`SPEC-LIB-001`）で、キャッシュ判定（`SPEC-XATTR-005`）の中心だが、テストが薄い。

`feat/selectable-hash-algorithm` で `hashcore/update_test.go` を追加し、次は検証されるようになった。

- 2 回目の呼び出しがキャッシュヒットになる（`changed == false`）
- 内容が変わったときに他のアルゴリズムの属性を削除する / 変わっていなければ残す / 未知の名前の属性も削除する

## まだ検証されていないこと

- `forceUpdate == true` で、キャッシュが有効でも再計算すること
- size だけが違う / mtime だけが違う場合に、それぞれ再計算になること
- キャッシュヒット時に `user.hasher.htime` だけが更新されること（`SPEC-XATTR-004`）
- 属性の書き込みに失敗したとき `UpdateError` を返し、`errors.As` で区別できること
- 書き込み順（他アルゴリズムの属性削除 → hash → htime → size → mtime）が途中で失敗した場合に、次回の実行で再計算されること（ARCHITECTURE 第 4 節の「自動修復」の性質）

xattr に対応しないファイルシステムでは属性のテストが失敗しうるので、既存のテストと同じく書き込みに失敗したら `t.Skip` する。
`````

# 設計: `UpdateHashStrictly` の残りのケースをテストする

## 目的

Issue #420 が挙げる 5 項目を `hashcore/update_test.go` のテストで押さえ、`SPEC-XATTR-004` / `SPEC-XATTR-005` と ARCHITECTURE 第 4 節の「書き込み順による自動修復」が、コードの変更で黙って壊れないようにする。

**外から見える振る舞いは一切変えない。** 本番コードの変更は、テストから属性の書き込みを観察・失敗させるための非公開の差し替え口 1 か所だけで、公開 API（`SPEC-LIB-001`）の識別子も、書き込む属性も変わらない。

## 現状（出発点）

### `UpdateHashStrictly` の配線（`hashcore/hasher.go`）

1. `OpenFile` で読み取り専用に開き、`file.Stat()` から `size`（10 進）と `modTime`（`UnixNano`）を作る。
2. `contentChanged` = 記録済みの `user.hasher.size` / `user.hasher.mtime` のどちらかが現在値と一致しない。
3. `user.hasher.{alg}` があり、`!forceUpdate && !contentChanged` なら **キャッシュヒット**: `updateHashCheckedTime` で htime だけを書き、保存値から `NewHashFromString` で `Hash` を作って `changed=false` で返す。htime の書き込みに失敗したら `NewUpdateError` で包んで返す（値は返す）。
4. それ以外は `CalcHash` で計算し、次の順で書く。どれかが失敗したら、その時点で `changed=true`・計算済みの `hash`・`UpdateError` を返し、以降は書かない。
   1. `contentChanged` のときだけ `removeOtherHashXattrs`（`removeXattrsIf` → `RemoveXattr`）
   2. `SetXattr(alg.AttrName, hash)`
   3. `updateHashCheckedTime`（`SetXattr(htime)`）
   4. `SetXattr(size)`
   5. `SetXattr(mtime)`

属性の書き込みはすべて `hashcore/xattr.go` の `SetXattr`（`xattr.FSet`）と `RemoveXattr`（`xattr.FRemove`）の 2 関数を通る。読み取りは `GetXattr`（`xattr.FGet`）で、失敗は空文字列に潰される。

`UpdateError`（`hashcore/update_error.go`）は値型の構造体で、`Unwrap` で原因を返す。

### 既存のテスト（`hashcore/update_test.go`）

| テスト | 押さえていること |
| --- | --- |
| `TestUpdateHashStrictly_cacheHit` | 2 回目が `changed=false` で同じ値 |
| `..._removesOtherAlgorithmsWhenChanged` | 内容変更後の再計算で他アルゴリズムの属性を消す |
| `..._keepsOtherAlgorithmsWhenUnchanged` | 内容が同じなら `forceUpdate` でも消さない |
| `..._removesUnknownAlgorithms` | 未知の名前の `user.hasher.*` も消し、他のツールの属性は残す |

`forceUpdate=true` は `keepsOtherAlgorithmsWhenUnchanged` で使われているが、そこで見ているのは削除の有無で、「キャッシュが有効でも再計算したか」は見ていない。

### 既にあって使えるもの

- `update_test.go` のヘルパ: `makeXattrFile`（xattr 非対応なら `t.Skip`）、`getXattr`、`setXattr`、`appendTo`。新しいテストもこれを使う。
- `CalcHash`: 期待値の算出に使う（既存テストと同じ）。
- テストは `package hashcore`（内部テスト）なので、非公開の識別子を直接差し替えられる。
- 実験: macOS で `chmod 444` したファイルへの `xattr -w` は `Permission denied` で失敗した（2026-12-26、uid 501）。差し替え口を使わずに書き込み失敗を起こす手段はあるが、最初の書き込みで必ず失敗するので途中の段では止められない（決定 1）。

### 読んだ既存設計文書

- `SPECS.md`（本体・目次）、`docs/specs/xattr.md`、`docs/specs/lib.md` を読んだ。今回の設計を縛るのは次の項目。
  - `SPEC-XATTR-004`: 「キャッシュが有効で再計算しなかった場合も**この属性だけは更新される**」── テスト 3 の期待値。
  - `SPEC-XATTR-005`: 判定の 5 段の順序と、「削除はハッシュ値の書き込みより前に行う。削除に失敗したら、それ以降の属性を書かない」── テスト 1・2・5・6 の期待値。
  - `SPEC-LIB-001`: `hashcore` の公開範囲と「外部依存は `pkg/xattr` の 1 本のみ」── 差し替え口を非公開にし、テスト用の依存を足さない理由（決定 2）。
- `ARCHITECTURE.md`（本体・目次）、`docs/architecture/core.md`（第 4 節の書き込み順と自動修復、第 5 節）、`docs/architecture/errors.md`（`UpdateError` と二層の API）、`docs/architecture/testing.md`（第 12 節）を読んだ。第 4 節の「[5] の書き込み順序には意味がある」がテスト 5・6 の根拠。
- `docs/architecture/known-issues.md` は `UpdateHashStrictly` / `UpdateError` で grep して該当なし。B2〜B18 のどれも今回の対象に効かない。
- 読まなかった分割先: `docs/specs/overview.md` / `cli.md` / `fmt.md` / `out.md` / `limit.md`、`docs/architecture/packages.md` / `concurrency.md` / `dirdiff.md` / `build.md`。範囲が CLI・出力・並行処理・差分・ビルドで、`hashcore` の更新処理に関係しないため。

## 決定

| # | 論点 | 決定 | 理由 |
| --- | --- | --- | --- |
| 1 | 途中失敗をどう起こすか | `hashcore/xattr.go` に非公開のパッケージ変数を足し、テストから差し替えて「N 番目の書き込みで失敗」を注入する | ユーザーに確認して決定。読み取り専用化では最初の書き込みで必ず失敗し、途中の段で止められない。手で属性の状態を作る方法では、本番コードの書き込み順が入れ替わっても検出できない |
| 2 | 差し替え口の形 | `SetXattr` / `RemoveXattr` の中で呼ぶ `xattr.FSet` / `xattr.FRemove` を、非公開の変数 `xattrFSet` / `xattrFRemove` に置き換える | 書き込みの全経路がこの 2 関数を通るので、ここ 1 か所で観察と失敗注入の両方ができる。公開の識別子は増えず（`SPEC-LIB-001`）、テスト用ライブラリも足さない。`UpdateHashStrictly` の引数を変える案は公開 API を壊す |
| 3 | 変数名 | `xattrFSet` / `xattrFRemove` | `update_test.go` に既にヘルパ `setXattr` があり、`setXattr` という変数名は衝突する。元の関数名（`FSet` / `FRemove`）が分かる名前にした |
| 4 | テストからの差し替え方 | ヘルパ `stubXattrWrites(t, hook)` を足す。`hook(op, attrName)` が `nil` を返せば本物を呼び、エラーを返せばそれを返す。元の値は `t.Cleanup` で戻す | 「記録するだけ」と「N 番目で失敗」を 1 つのヘルパで書ける。`cmd` のテストで `rootCmd` を `t.Cleanup` で戻す慣習（CLAUDE.md）に揃える |
| 5 | 並列実行 | 差し替えるテストでは `t.Parallel()` を使わない | パッケージ変数を書き換えるため。既存のテストも `t.Parallel()` を使っていない |
| 6 | 「再計算した」ことの見分け方 | 判定材料（size / mtime / 強制）を変えるテストでは、事前に `user.hasher.sha1` を**正しい桁数のでたらめな値**（`strings.Repeat("0", 40)`）に書き換えておき、戻り値がでたらめな値ではなく `CalcHash` と一致することを見る。対照として、何も変えなければでたらめな値が返ることも 1 本で確かめる | `changed` だけだと「フラグは立てたが実は保存値を返した」誤りを見逃す。値で見れば、キャッシュを使ったか計算したかが直接分かる。16 進として正しい値にするのは、不正な 16 進だと `NewHashFromString` の失敗が握りつぶされて `nil` が返り、別の問題になるため（「触らないもの」） |
| 7 | size だけ・mtime だけの差の作り方 | ファイルは変えず、記録済みの `user.hasher.size` / `user.hasher.mtime` を別の値に書き換える | 判定は「記録値と現在値の比較」なので、どちらを動かしても同じ分岐を通る。ファイル側を動かすと mtime を `os.Chtimes` で戻す手間と、ファイルシステムの時刻精度への依存が入る |
| 8 | htime だけが更新されたことの確かめ方 | 書き込みを記録するフックで、キャッシュヒット時の書き込みが `set user.hasher.htime` の 1 回だけであることを見る。あわせて htime の値が前の値（事前に `"0"` にしておく）から変わり、他の属性の値が変わらないことを見る | 値の比較だけでは「同じ値で上書きした」を区別できない。記録なら書き込みそのものの有無が分かる |
| 9 | `UpdateError` の失敗の起こし方 | 決定 4 のフックで起こす（読み取り専用化は使わない） | 仕組みを 1 つに揃えられ、root で動く環境（権限で失敗しない）で skip する必要も無い |
| 10 | 書き込み順そのものの検証 | Issue には無いが、記録フックで順序（削除 → hash → htime → size → mtime）を 1 本で検証する | 決定 1 の差し替え口があれば数行で書け、途中失敗のテストより原因が読みやすい失敗になる。ARCHITECTURE 第 4 節の前提そのもの |
| 11 | xattr 非対応の環境 | すべて `makeXattrFile` から始め、非対応なら既存どおり `t.Skip` する | Issue の指定どおり。既存テストと同じ扱い |
| 12 | 実装の分け方 | フェーズに割らず 1 回で実装する | 変更は 2 ファイル（本番 1 か所の差し替え口と、テストの追加）で、層をまたがない |

## 変更点

### 1. `hashcore/xattr.go` ─ 非公開の差し替え口（決定 1〜3）

```go
// xattrFSet and xattrFRemove are replaced in tests to observe attribute
// writes or make them fail at a chosen step. Production code never changes them.
var (
	xattrFSet    = xattr.FSet
	xattrFRemove = xattr.FRemove
)

func SetXattr(file *os.File, attrName string, value string) error {
	return xattrFSet(file, attrName, []byte(value))
}

func RemoveXattr(file *os.File, attrName string) error {
	return xattrFRemove(file, attrName)
}
```

`GetXattr`（`FGet`）と `removeXattrsIf` の `FList` は差し替えない。読み取りの失敗は空文字列に潰される設計（core.md 第 5 節）で、今回の 5 項目に読み取り失敗は無いため。

### 2. `hashcore/update_test.go` ─ ヘルパとテストの追加

ヘルパ（決定 4）:

```go
// stubXattrWrites routes SetXattr and RemoveXattr through hook. When hook
// returns nil the real call is made; otherwise its error is returned.
// op is "set" or "remove".
func stubXattrWrites(t *testing.T, hook func(op, attrName string) error)

// recordXattrWrites is stubXattrWrites with a hook that records "op name".
func recordXattrWrites(t *testing.T) *[]string
```

ファイルの準備（`makeXattrFile` や `setXattr` による属性の仕込み）はフックを入れる**前**に済ませる。ヘルパの `setXattr` も `SetXattr` を通るため。

追加するテスト:

| # | テスト名 | 手順 | 期待 |
| --- | --- | --- | --- |
| 0 | `..._returnsCachedValue` | 計算 → sha1 属性をでたらめな値に → 呼ぶ | `changed=false`、戻り値がでたらめな値（決定 6 の対照） |
| 1 | `..._forceUpdateRecalculates` | 同上 → `forceUpdate=true` で呼ぶ | `changed=true`、戻り値と属性が `CalcHash` の値 |
| 2a | `..._sizeMismatchRecalculates` | 同上 → `user.hasher.size` を別の値に → 呼ぶ | `changed=true`、戻り値が `CalcHash` の値、size が現在値に戻る |
| 2b | `..._mtimeMismatchRecalculates` | 同上 → `user.hasher.mtime` を別の値に → 呼ぶ | 同上（mtime が現在値に戻る） |
| 3 | `..._cacheHitUpdatesOnlyHtime` | 計算 → htime を `"0"` に → 記録フック → 呼ぶ | 記録が `["set user.hasher.htime"]` だけ。htime ≠ `"0"`、hash / size / mtime は前と同じ |
| 4a | `..._updateErrorOnRecalculation` | 新しいファイル → 全書き込み失敗のフック → 呼ぶ | `changed=true`、戻り値が `CalcHash` の値、`errors.As(err, &UpdateError{})` が真、`errors.Is(err, 注入したエラー)` が真 |
| 4b | `..._updateErrorOnCacheHit` | 計算 → htime の書き込みだけ失敗 → 呼ぶ | `changed=false`、戻り値が保存値、`errors.As` で `UpdateError` |
| 5 | `..._writeOrder` | sha1 と sha256 で計算 → 内容を変更 → 記録フック → sha1 で呼ぶ | 記録が `remove user.hasher.sha256` → `set user.hasher.sha1` → `set …htime` → `set …size` → `set …mtime` の順 |
| 6 | `..._recoversAfterPartialWrite` | 5 段それぞれをサブテストにする（`t.Run`）。sha1 と sha256 で計算 → 内容を変更 → k 段目で失敗するフック → sha1 で呼ぶ → フックを外して再度呼ぶ → もう一度呼ぶ | 1 回目: `UpdateError`、k 段目より後の書き込みが記録に無い。2 回目: `changed=true`、戻り値が `CalcHash` の値、`err == nil`。3 回目: `changed=false`（キャッシュが回復） |

テスト 6 の補足:

- k = 削除のとき、sha1 属性は古い値のまま残ることも確かめる（`SPEC-XATTR-005` の「削除に失敗したら、それ以降の属性を書かない」）。
- フックを外すのはサブテスト内で `stubXattrWrites` を入れたまま戻せるよう、フック側で「失敗を有効にするか」のフラグを持たせるか、2 回目の前に元の関数へ戻す。どちらにするかは実装時に決めてよい（結果に差が無い）。
- 2 回目に `changed=true` になる根拠は、mtime が最後に書かれるので、どの段で止まっても記録済み mtime が古いまま残ること（core.md 第 4 節）。

## 触らないもの

| 触らないもの | 理由 |
| --- | --- |
| `UpdateHashStrictly` の本体と書き込み順 | 今回はテストを足すだけ。振る舞いを変えない |
| キャッシュヒット時に保存値が不正な 16 進だと、`NewHashFromString` のエラーを捨てて `nil` の `Hash` と `nil` のエラーを返す点（`hashcore/hasher.go` のキャッシュヒット分岐） | 調査中に見つけたが、Issue #420 の範囲外で、直すと公開 API の振る舞いが変わる。#423 に切り出した |
| `GetXattr` が読み取り失敗を空文字列に潰す設計 | core.md 第 5 節で意図された設計（`SPEC-OVERVIEW-003`） |
| `internal/hasher` の `UpdateHash`（非厳格版）のテスト | Issue の対象は `hashcore.UpdateHashStrictly` |
| テスト用の外部ライブラリ（モック生成など） | 既存の `testify` で足りる |

## 実装手順

1. `hashcore/xattr.go` に `xattrFSet` / `xattrFRemove` を足し、`SetXattr` / `RemoveXattr` をそれ経由にする。`go test ./...` が変わらず通ることを確かめる。
2. `hashcore/update_test.go` に `stubXattrWrites` / `recordXattrWrites` を足す。
3. テスト 0〜6 を足す。
4. 各テストが本当に効いているかを、本番コードを一時的に壊して確かめる（「検証」の手動 2）。
5. `golangci-lint run` と `go test ./...` を通す。

## 検証

### 自動

| 対象 | 確認すること |
| --- | --- |
| 追加したテスト 0〜6 | すべて通る |
| 既存の `hashcore` のテスト（`update_test.go` の 4 本、`hasher_test.go`、`attrname_test.go`、`hashalg_test.go`） | 変更なく通る ── 差し替え口を入れても既定の振る舞いが同じであることの確認 |
| `go test ./...` 全体 | `internal/hasher` / `cmd` / `hashcore/imohash` のテストが変わらず通る（`SetXattr` / `RemoveXattr` の呼び出し側） |
| `go test -race ./hashcore/...` | パッケージ変数の差し替えで競合が出ない |
| `golangci-lint run` | 新たな指摘が無い |

### 手動

1. `go build -o /tmp/hasher .` でビルドし、適当なファイルで `hasher update <file>` → `xattr -l <file>` を実行する。付く属性（`user.hasher.sha1` / `htime` / `mtime` / `size`）と値の形が変更前と同じであること。
2. テストが効いていることを確かめるため、`UpdateHashStrictly` を一時的に次のように壊し、それぞれ該当テストが**失敗する**ことを見てから元に戻す。
   - `if !forceUpdate && !contentChanged` の `!forceUpdate &&` を消す → テスト 1 が失敗
   - `contentChanged` の式から mtime の比較を消す → テスト 2b が失敗
   - キャッシュヒット分岐で size も書き直す → テスト 3 が失敗
   - `SetXattr(size)` と `SetXattr(mtime)` を入れ替える → テスト 5 と、テスト 6 の k = size のサブテストが失敗
   - `NewUpdateError(err)` を `err` に変える → テスト 4a が失敗

## 見送った案

| 案 | 見送った理由 |
| --- | --- |
| 途中失敗の状態を手で作る（hash だけ新しく size/mtime は古い、など）だけにして、本番コードを変えない | ユーザーに確認して見送り。本番コードの書き込み順を入れ替えても検出できない |
| ファイルを読み取り専用にして書き込みを失敗させる | 最初の書き込みで必ず失敗し、途中の段を選べない。root では失敗しないので skip が要る。差し替え口を入れる以上、仕組みを 2 つ持つ理由が無い（決定 9） |
| `UpdateHashStrictly` に書き込み関数を引数やオプションで渡す | 公開 API の形が変わり、下流のビルドを壊す（`SPEC-LIB-001`） |
| 差し替え口を `UpdateHashStrictly` 専用のフック（`func(step string) error`）にする | 書き込みの全経路は `SetXattr` / `RemoveXattr` の 2 関数に集まっているので、そこを差し替える方が本番コードの変更が小さく、`removeXattrsIf` 内の削除も同じ口で捕まえられる |
| size / mtime の差をファイル側で作る（追記して `os.Chtimes` で時刻を戻す等） | 判定上は記録値を動かすのと同じ分岐で、時刻精度への依存が増える（決定 7） |

## 実装後に更新する文書

外から見える振る舞いは変わらないので、`SPECS.md` は更新不要。

| 文書 | 該当箇所 | すること |
| --- | --- | --- |
| `docs/architecture/testing.md` | 第 12 節の表の `hashcore/update_test.go` の行 | 押さえている内容に今回の 5 項目と書き込み順を足す |
| `docs/architecture/testing.md` | 第 12 節の表の後（`attrname_test.go` の段落の後） | 書き込みの差し替え口の存在と、差し替えるテストを並列にしない理由を 1 段落足す |
| `docs/architecture/core.md` | 第 5 節「属性の読み書きはファイルディスクリプタ経由」 | `SetXattr` / `RemoveXattr` が非公開変数を経由する理由を 1 文足す |

### `ARCHITECTURE.md` の下書き

#### `docs/architecture/testing.md` — 表の `hashcore/update_test.go` の行を置き換える

```markdown
| `hashcore/update_test.go` | `UpdateHashStrictly` のキャッシュヒット（保存値を返し htime だけを書く）、`forceUpdate` と size / mtime の不一致による再計算、他のアルゴリズムの属性の削除（内容が変わったときだけ消す、未知の名前も消す）、書き込み順、書き込み失敗時の `UpdateError`、途中で失敗した後の次回の再計算。xattr 非対応なら skip |
```

#### `docs/architecture/testing.md` — `attrname_test.go` の段落の後に足す

```markdown
`hashcore/update_test.go` は、属性の書き込みを `stubXattrWrites` で差し替えて観察し、任意の段で失敗させる。差し替えの対象は `hashcore/xattr.go` の非公開変数 `xattrFSet` / `xattrFRemove` で、`SetXattr` / `RemoveXattr` はこれを経由する。読み取り専用のファイルでは最初の書き込みで失敗してしまい、第 4 節の「途中で失敗しても次回に再計算される」性質を段ごとに確かめられないため。パッケージ変数を書き換えるので、これらのテストは `t.Parallel()` を使わない。
```

#### `docs/architecture/core.md` — 第 5 節「属性の読み書きはファイルディスクリプタ経由」の段落の後に足す

```markdown
`SetXattr` / `RemoveXattr` は `xattr.FSet` / `xattr.FRemove` を直接呼ばず、非公開のパッケージ変数 `xattrFSet` / `xattrFRemove` を経由する。テストから書き込みの順序を観察し、任意の段で失敗させるための差し替え口で、本番コードが書き換えることは無い（第 12 節）。
```
