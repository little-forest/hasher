## 12. テストの現状

テストは `hashcore` / `hashcore/imohash` / `internal/hasher` / `cmd` の 4 パッケージにある。`internal/term` と `internal/fsutil` にはテストが無い。

| ファイル | 対象 |
| --- | --- |
| `hashcore/hasher_test.go` | `CalcHash` の成功・失敗と、ファイルを閉じること |
| `hashcore/attrname_test.go` | **拡張属性名とアルゴリズム名の固定**（`SPEC-XATTR-001`〜`006` / `SPEC-LIB-001`） |
| `hashcore/helper_test.go` | ダミーファイル生成ヘルパ |
| `hashcore/hashalg_test.go` | `RegisterFileHasher` の登録・二重登録の panic、`imohash` を import しないと `NewHashAlgFromString("imohash")` が `nil` になること |
| `hashcore/update_test.go` | `UpdateHashStrictly` のキャッシュヒット（保存値を返し htime だけを書く）、`forceUpdate` と size / mtime の不一致による再計算、他のアルゴリズムの属性の削除（内容が変わったときだけ消す、未知の名前も消す）、書き込み順、書き込み失敗時の `UpdateError`、途中で失敗した後の次回の再計算。xattr 非対応なら skip |
| `hashcore/imohash/imohash_test.go` | 属性名、`imohash.SumFile` との一致（閾値の前後）、標本の外側の変更で値が変わらないこと、sha1 と混ぜたときの削除 |
| `internal/hasher/hasher_test.go` | `UpdateHash` の基本動作 |
| `internal/hasher/filediff_test.go` | `FileDiff` の生成 |
| `internal/hasher/dirdiff_test.go` | `DirDiff.Compare` の 6 シナリオ（全ステータスを網羅） |
| `internal/hasher/helper_test.go` | テスト用のダミーファイル生成・更新時刻操作ヘルパ |
| `cmd/update_test.go` | `update`（非再帰）が失敗時に error を返し、Usage を出さないこと（旧 B1 の回帰テスト） |
| `cmd/version_test.go` | `version` の出力書式（`SPEC-CLI-110`） |
| `cmd/algorithm_test.go` | `-a` の既定が sha1 であること、アルゴリズムごとの桁数、不正な値のエラー（`compare` / `dirdiff` を含む）、`-a imohash update` が書く属性 |
| `internal/hasher/hashstore_test.go` | `LoadHashData` のアルゴリズム検証（一致・不一致・未知）、不正な行で位置付きのエラーになること（旧 B5 の回帰テスト）、1 行目の列数が後の行に要求されないこと、キーにアルゴリズムが含まれること |
| `cmd/duplicate_test.go` | `duplicate` に不正な TSV を渡すと error を返すこと（旧 B5 の回帰テスト） |

**差分アルゴリズムの検証が最も厚い。** `dirdiff_test.go` は同一・追加・削除・リネーム・新旧の相違を組み合わせた 6 パターンを持ち、各シナリオの期待結果がコメント図で示されている。

ヘルパにはファイルのコピー後に**更新時刻を元ファイルに合わせる処理**があり、これが「同一」判定を成立させる前提になっている。差分判定が更新時刻に依存するため、テストの再現性にはこの操作が不可欠。

`attrname_test.go` はパッケージ名の変更が属性名に漏れることを防ぐためだけに置かれている。`hashcore` が公開ライブラリになった以上、属性名は Go の識別子とは独立した外部契約であり、リファクタリングで一緒に動いてはならない。

`hashcore/update_test.go` は、属性の書き込みを `stubXattrWrites` で差し替えて観察し、任意の段で失敗させる。差し替えの対象は `hashcore/xattr.go` の非公開変数 `xattrFSet` / `xattrFRemove` で、`SetXattr` / `RemoveXattr` はこれを経由する。読み取り専用のファイルでは最初の書き込みで失敗してしまい、第 4 節の「途中で失敗しても次回に再計算される」性質を段ごとに確かめられないため。パッケージ変数を書き換えるので、これらのテストは `t.Parallel()` を使わない。

`cmd` のテストはグローバルな `rootCmd` を共有するため、`SetArgs` / `SetOut` / `SetErr` を `t.Cleanup` で必ず戻す。フラグの値も `Execute` をまたいで残るので、`-a` を渡したテストは既定値に戻す（`cmd/algorithm_test.go` の `runRoot`）。

### 検証されていない領域

- ツリー全体の再帰比較（`DirDiffRecursively`）— 課題 B11 が見逃されていた理由
- ワーカープールとワーカー数調整 — 課題 B4 / B14 が該当
- TSV / JSON の出力書式
- `compare` / `dirdiff` / `clear` / `show` / `find` / `list-hash` / `duplicate` の CLI 層（`-a` の検証と、`duplicate` の不正な TSV の 1 件を除く）— 課題 B6 が該当

**課題 B4・B11 がいずれも未テスト領域で起きている**点は、テストの手薄な箇所と不具合の分布が一致していることを示している。旧 B1 と旧 B5 も同じ理由で見逃されていたため、修正と同時にテスト（`cmd/update_test.go`、`internal/hasher/hashstore_test.go` と `cmd/duplicate_test.go`）を追加した。

`internal/hasher/hasher_test.go` には拡張属性の保存を検証するコードがコメントアウトされて残っている。ファイルシステムが xattr に対応しない環境（RAM ディスクなど）でのテスト失敗を避けるための措置と思われる。

---
