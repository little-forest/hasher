# SPECS.md — hasher 仕様書

hasher の**外から見える振る舞い**を定義する文書。CLI の契約、データ形式、拡張属性インタフェース、公開ライブラリインタフェース、端末出力を扱う。

内部実装（モジュール構成・アルゴリズム・設計判断の理由）は [ARCHITECTURE.md](./ARCHITECTURE.md) を参照。**同じ事実を両方には書かない。**

## この文書の読み方

- 各項目に `SPEC-<領域>-<3桁>` の ID を振る。ID は削除しても再利用しない。設計文書やコミットメッセージからはこの ID で名指しする。
- **本書は現行実装の振る舞いを記述したもの**であり、「あるべき仕様」ではない。実装が意図どおり動いていないと判断した箇所は ⚠️ **既知の不具合** として明示し、`ARCHITECTURE.md` の課題番号（B2〜B18）を併記する。
- 記載内容は 2026-08-23 時点の `refactor/go-cli-alignment` に基づき、実際にビルドして動作を確認している。

---

## 目次

詳細は領域ごとのファイルに分けてある。ID の `<領域>` がファイルの単位。

| ファイル | 範囲 | ID |
| --- | --- | --- |
| [docs/specs/overview.md](./docs/specs/overview.md) | 1. 概要（hasher とは、対象プラットフォーム、拡張属性への依存） | `SPEC-OVERVIEW-*` |
| [docs/specs/cli.md](./docs/specs/cli.md) | 2. 共通仕様（コマンド体系・グローバルフラグ、終了コード、引数）と 3. サブコマンド | `SPEC-CLI-*` |
| [docs/specs/fmt.md](./docs/specs/fmt.md) | 4. データ形式（TSV、JSON、ハッシュ値の表記、ハッシュアルゴリズム） | `SPEC-FMT-*` |
| [docs/specs/xattr.md](./docs/specs/xattr.md) | 5. 拡張属性インタフェース（属性名と値、キャッシュ有効性の判定、削除範囲） | `SPEC-XATTR-*` |
| [docs/specs/lib.md](./docs/specs/lib.md) | 6. 公開ライブラリインタフェース（`hashcore`） | `SPEC-LIB-*` |
| [docs/specs/out.md](./docs/specs/out.md) | 7. 端末出力（マーク、進捗、色、エラーメッセージ） | `SPEC-OUT-*` |
| [docs/specs/limit.md](./docs/specs/limit.md) | 8. 受け入れている制約 | `SPEC-LIMIT-*` |
