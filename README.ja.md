# 🎨 Go Comic Kit

[![CI](https://github.com/shouni/go-comic-kit/actions/workflows/ci.yml/badge.svg)](https://github.com/shouni/go-comic-kit/actions/workflows/ci.yml)
[![Status](https://img.shields.io/badge/Status-Active-brightgreen)](#)
[![Language](https://img.shields.io/badge/Language-Go-blue)](https://go.dev/)
[![Go Version](https://img.shields.io/github/go-mod/go-version/shouni/go-comic-kit)](https://go.dev/)
[![GitHub tag (latest by date)](https://img.shields.io/github/v/tag/shouni/go-comic-kit)](https://github.com/shouni/go-comic-kit/tags)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Go Reference](https://pkg.go.dev/badge/github.com/shouni/go-comic-kit.svg)](https://pkg.go.dev/github.com/shouni/go-comic-kit)

[English](README.md) | 日本語

## 🚀 概要 (About) - 1 作品 1 state、コマ単位で撃ち直せる漫画生成

**Go Comic Kit** は、AI による**キャラクターの一貫性を維持した漫画生成**のためのツールキットです。

1作品の全状態を1つの state ドキュメント（`MangaState`）に持ち、章立て・章台本・デザインシート・パネル・ページの各工程を**冪等な操作**として提供します。「12パネル中3番だけシードを振り直して再生成」が API としてそのまま表現できます。

---

## ✨ 提供機能 (Features)

* **📄 MangaState = 唯一の真実源**
  1作品の全状態（台本・登場キャラ・パネル/ページの生成条件・成果物URL）を1つの状態ドキュメントとして永続化。履歴一覧・詳細参照はアプリ側が state を読むだけで実現できます。

* **🔁 冪等・工程単位の操作**
  `GenerateOutline` が原稿から state を新規作成し、以降の操作は state を受け取って更新済み state を返します。MCP ツール（`regenerate_panel` 等）と1対1で対応します。

* **👥 マルチキャラクター・パネル**
  パネルは「発話者1人」ではなく **登場キャラクターの集合**（`Characters []PanelCharacter`）として表現。感情・アクション（関係性）・配置・扱い（primary/secondary/background）を個別に指定でき、発話しない primary/secondary キャラクターにも参照画像が添付されるため同一性が崩れません（background は参照画像の対象外）。

* **🧬 3-Factor Consistency Control**
  **Seed値**（基盤）、**参照アセット**（外見）、**VisualCues/言語指示**（詳細）の3要素でキャラクターの一貫性を制御し、生成条件は `GenerationRecord` として state に永続化されます。
  **シードは指定したときだけ送ります。** シードを受け付けない画像モデルがあるため、キットが代わりに付けることはしません。指定が無いときはモデルが選び、その値は返ってこないので `UsedSeed` は 0 と記録されます。同じ絵を再現したいときは、シードを受け付けるモデルに明示して渡してください。

* **📐 構造化出力（Constrained Decoding）**
  台本生成は `ResponseJSONSchema`（素の JSON Schema）によりモデル出力が**文法レベルでスキーマに制約**されます。JSON の破綻を事後修復ではなく発生源で防ぎ、`prominence` や `kind` は Enum 制約で不正値を排除します。

* **✏️ 編集モードによる再生成**
  シードの振り直しに加え、既存の生成済み画像に対する**指示ベースの部分編集**（`EditPrompt`）に対応。「構図はそのままで表情だけ笑顔に」のような修正がパネル・ページ単位で可能です。

* **📝 プロンプトはすべてアプリが持つ（DI 必須）**
  5操作すべてのプロンプトを `workflow.Args` で**必ず注入**します。キットは内蔵プロンプトを持ちません。プロンプトは作品ごとに作り込む文言で、キットに置くと1文字変えるたびにキットのリリースが必要になるためです（[詳細](docs/configuration.md#prompt-injection)）。

* **🌍 Multi-Backend Asset Support**
  参照画像の送り方は `workflow` が組み立てます。`gs://` は転送せず URI のまま渡し（Vertex AI がモデル側で解決するため、取得もアップロードも起きません）、`gs://` 以外の参照（一時的な上書き URL など）だけを取得してインラインで送ります。取得には時間とサイズの上限が掛かり、MIME type は内容から判定します。解決は重複排除（singleflight）の内側にあるので、同じ内容の同時呼び出しが同じ画像を人数分ダウンロードすることはありません。操作層は「どの画像を何番目に添付したか」だけを扱います。

* **🎬 カット表からキーフレーム**
  `ImportShotList` は、呼び出し側が書いたカット表（カット ID、ショット、場所、絵の内容、登場人物）を、テキスト生成なしで1カット1パネルの単独静止画の state にします。パネルは通常のパネル操作で描くので、キャラクターの一貫性・シード・再生成はそのまま使えます。プロンプト実装には state の用途と比率が渡るので、漫画のコマではなく全面の静止画として指示できます。この state にページはありません（[詳細](docs/schema.md#keyframes-purpose-keyframes)）。

* **📜 書いた台本をページ割りごと取り込む**
  `ImportScript` は、kit の外で書かれた漫画の台本一式（章・ページ・段・コマ。コマごとにショット、場所、登場人物、セリフ）を、テキスト生成なしでページ割りと段組みごと記録します。段はコマを相対幅（例：6:4）で並べ、各コマは自分の枠にいちばん近い比率で描くので、ページに置くときの切り落としはわずかです。生成した台本も、章を書いた時点で同じように段組みが決まります（[詳細](docs/schema.md#page-layouts)）。
  ページは画像モデルに組ませる代わりに、コードで組むこともできます（`PageComposition: "layout"`）。コマを枠に合わせて切り抜き、枠線を引き、吹き出し・ナレーション枠・歌詞のキャプションで写植します。AI 呼び出しはないので、台本を直したページの写植のやり直しは無料です。フォントは呼び出し側が渡します（`workflow.Args.LetteringFont`）（[詳細](docs/schema.md#page-composition)）。

* **🔂 AI 呼び出しの重複排除**
  同一内容のテキスト/画像生成リクエストの同時実行は `singleflight` で1回の API 呼び出しにまとめられます（Cloud Tasks の at-least-once 配信やリトライ対策）。対象はプロセス内の in-flight のみで、恒久的な冪等性は `GenerationRecord` を用いたアプリ側の判断で行います。

---

## 📦 パッケージ構成 (Package Structure)

**ports による抽象化**を境界とし、生成の各工程を独立した戦略として入れ替え可能にしています。公開パッケージは利用実態に合わせて5つに絞り、それ以外（工程の実行実体・比率の語彙）は `internal/` 配下に置いています。

```text
go-comic-kit/
├── comic/                 # 【データモデル】MangaState とその操作メソッド。※全ての起点。
├── ports/                 # 【契約】操作の Interface、入出力の型、Config。
├── workflow/              # 【統合管理】操作を組み立て（Kit / New）、Operations を実装。singleflight による重複排除もここ。
├── store/                 # 【永続化】MangaState (comic_state.json) の Load/Save。
├── asset/                 # 【配置規約】成果物の配置パスを決める唯一の場所。
└── internal/
    ├── operations/        # 【実行実体】Outline/Chapter/Design/Panel/Page の具体的なプロセス実装。
    ├── layout/            # 【定数】アスペクト比・画像サイズの定義と正規化。
    └── lettering/         # 【写植】既定の Letterer。コードで組むページの吹き出し・ナレーション枠・歌詞のキャプション。
```

`internal/` 配下は `workflow` からしか使われない実装の詳細です。将来これらへの直接アクセスが必要な消費側が現れた場合は、パッケージを `internal/` の外へ移動するだけで公開できます。

---

## 🚦 使い方 (Usage)

`workflow.New` が設定とクライアント群から全操作を組み立てます。

```go
ops, err := workflow.New(workflow.Args{
	// Config は実行制御だけ（並列数・間隔・タイムアウト・各種上限）。すべて任意で、
	// ゼロ値なら ApplyDefaults が補完する。モデル・画風・比率・解像度は呼び出しごとに渡す
	Config:          ports.Config{},
	Downloader:      httpClient,      // ports.Downloader（参照画像の取得だけに使います）
	Reader:          reader,          // ports.ContentReader（go-remote-io で GCS/ローカル/HTTP）
	Writer:          writer,
	AIClient:        aiClient,        // genai-kit の gemini.Generator。台本生成・画像生成の両方に使用
	Characters:      characters,      // go-character-kit (characters.json)

	// プロンプトは5つとも必須。キットは内蔵しない（上の「プロンプトはすべてアプリが持つ」）
	OutlinePrompt:       outlinePrompt,
	ChapterScriptPrompt: chapterPrompt,
	DesignSheetPrompt:   designPrompt,
	PanelPrompt:         panelPrompt,
	PagePrompt:          pagePrompt,
})
if err != nil {
	return err
}

// 章立て → 章ごとの台本 → デザインシート → パネル → ページ
// モデル名は毎回渡す（必須）。画風・比率・解像度も同じくここで指定する
state, _ := ops.Outline.GenerateOutline(ctx, ports.OutlineRequest{
	SourceURL: "gs://bucket/article.md", Model: textModel,
})
state.ID = workID // 作品IDはキットが設定しないため、アプリ側で採番して設定する
state, _ = ops.ChapterScript.GenerateChapterScript(ctx, state, "ch01", ports.ChapterScriptOptions{Model: textModel})
state, _ = ops.DesignSheet.GenerateDesignSheet(ctx, state, ports.DesignSheetRequest{
	CharacterIDs: []string{"zundamon"}, JobID: jobID, OutputDir: outDir, Model: imageModel,
})
state, _ = ops.Panel.GeneratePanel(ctx, state, "ch01-p01", ports.GenerateOptions{OutputDir: outDir, Model: imageModel})
state, _ = ops.Page.ComposePage(ctx, state, 1, ports.GenerateOptions{OutputDir: outDir, Model: imageModel})

// 全パネル・全ページの一括生成（Config.MaxConcurrency で並列化）
state, _ = ops.Panel.GenerateAllPanels(ctx, state, ports.BatchOptions{OutputDir: outDir, Model: imageModel})
state, _ = ops.Page.ComposeAllPages(ctx, state, ports.BatchOptions{OutputDir: outDir, Model: imageModel})

// state を保存（これが唯一の真実源。再生成はこの state を読み直して同じ操作を呼ぶだけ）
_, _ = store.Save(ctx, writer, state, outDir)
```

再生成の例: `ops.Panel.GeneratePanel(ctx, state, "ch01-p03", ports.GenerateOptions{Seed: &newSeed})`（シード振り直し）、`ports.GenerateOptions{EditPrompt: "表情を笑顔に変える"}`（既存画像の部分編集）。

**稼働中に変わるロスター。** キャラクターのロスターは各操作に組み込まれるので、再読み込みした `characters.json` に追従するには操作を組み直します。`workflow.Kit` を一度だけ作り、ロスターごとに `kit.Operations(characters)` を呼んでください。同じ Kit から作った操作はすべて AI 呼び出しのガード（間隔・時間上限）と重複排除を共有します。`workflow.New` を呼ぶたびにガードは別々に作られます。`workflow.New` は `NewKit` のあとに `Operations` を呼ぶのと同じです。

```go
kit, err := workflow.NewKit(args) // ここでは args.Characters を読まない
// ... 起動時と再読み込みのたびに:
ops, err := kit.Operations(currentRoster)
```

---

## 📚 ドキュメント

| ドキュメント | 内容 |
| --- | --- |
| [スキーマ (comic.MangaState)](docs/schema.md) | データモデル、state ヘルパー、ページ割りとキャラクター正規化の規則 |
| [設定と差し替え (Config / DI)](docs/configuration.md) | `ports.Config`、プロンプトの DI、`workflow.Args` の依存 |
| [操作セット (Operations)](docs/operations.md) | 各操作（カット表の取り込みを含む）と一括生成、呼び出し単位の上書き、エラーの分類 |
| [成果物の配置 (asset)](docs/assets.md) | 保存パスの規約とファイル名の生成 |
| [非推奨 (Deprecations)](docs/deprecations.md) | v1 で非推奨・削除した名前と置き換え先、v2 で変えるもの |

---

## 🤝 依存関係 (Dependencies)

* [shouni/genai-kit](https://github.com/shouni/genai-kit) - Vertex AI クライアント（構造化出力対応）と画像生成（`imagegen`）
* [shouni/go-character-kit](https://github.com/shouni/go-character-kit) - キャラクター資産（characters.json）管理
* [shouni/go-remote-io](https://github.com/shouni/go-remote-io) - GCS/ローカル/HTTP 対応の読み書き抽象化

## 📜 ライセンス (License)

このプロジェクトは [MIT License](https://opensource.org/licenses/MIT) の下で公開されています。
