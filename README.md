# cfpatch

CurseForge Modpack パッチャー CLI ツール。
`lwjgl3ify-*-curse.zip` の自動取得・展開・`manifest.json` パッチ、GitHub URL からの CurseForge 外 Mod (`overrides/mods/`) 自動取得、ローカルオーバーレイ・Mod 除外・再 zip をまとめて行えます。

## ビルド

```bash
go build -o cfpatch ./cmd/cfpatch
```

## 使い方

### 1. ワンライナーで `lwjgl3ify` + GitHub Mod を当てて再 zip

```bash
./cfpatch apply input.zip -o output.zip \
  --lwjgl3ify \
  --ram 8192 \
  --git-mod https://github.com/GTNewHorizons/EnderIO \
  --git-mod https://github.com/GTNewHorizons/Backhand/releases/tag/1.9.0
```

- `--lwjgl3ify` は `GTNewHorizons/lwjgl3ify` の最新リリースから `lwjgl3ify-*-curse.zip` を自動取得し、`overrides/patches/`・`overrides/libraries/` の展開と `manifest-additions.json` のマージを行います（特定バージョン固定は `--lwjgl3ify-tag 3.1.1`）。
- `--git-mod` は GitHub のリポジトリ URL / リリースタグ URL / 直接ダウンロード URL / `owner/repo[@tag]` に対応し、`-sources.jar` / `-dev.jar` / `-api.jar` 等を除外して本体 `.jar` を自動選択し `overrides/mods/` に配置します。
- ダウンロードしたファイルは `~/.cache/cfpatch/` にキャッシュされます（再取得したい場合は `--no-cache`）。

### 2. レシピファイル (`cfpatch.json`) で再現可能にパッチ適用

```bash
./cfpatch init cfpatch.json
./cfpatch apply input.zip -c cfpatch.json -o output.zip
```

レシピ例:

```json
{
  "lwjgl3ify": {
    "enabled": true,
    "tag": "latest"
  },
  "manifest": {
    "name": "MODERN1.7.10 Skyblock",
    "version": "0.0.1",
    "minecraft": {
      "recommendedRam": 8192
    }
  },
  "gitMods": [
    "https://github.com/GTNewHorizons/EnderIO",
    "https://github.com/GTNewHorizons/Backhand/releases/tag/1.9.0",
    {
      "url": "https://github.com/GTNewHorizons/EnderCore",
      "tag": "0.6.1",
      "asset": "endercore-*.jar"
    }
  ],
  "overlays": [
    "./extra-overrides"
  ],
  "mods": {
    "add": ["./local-mods"],
    "removeOverrides": ["old-mod-*.jar"],
    "removeProjectIds": [123456],
    "removeFileIds": []
  }
}
```

### 3. Modpack の中身を確認

```bash
./cfpatch inspect Modern1.7.10SkyBlock-0.0.1.zip
```

## 主なフラグ (`cfpatch apply`)

| フラグ | 説明 |
|---|---|
| `-o, --output <path>` | 出力 zip パス（省略時: `<input>-patched.zip`） |
| `-c, --config <path>` | JSON レシピファイル |
| `--lwjgl3ify` | 最新の `lwjgl3ify-*-curse.zip` を自動適用 |
| `--lwjgl3ify-tag <tag>` | 指定タグの `lwjgl3ify` を適用 |
| `--git-mod <url>` | GitHub Release から Mod `.jar` を取得し `overrides/mods/` へ追加（複数指定可） |
| `--patch-zip <path>` | ローカルのパッチ zip を適用（複数指定可） |
| `--overlay <dir>` | ローカルのオーバーレイフォルダを適用（複数指定可） |
| `--add-mod <path>` | ローカルの `.jar` またはフォルダを `overrides/mods/` へ追加（複数指定可） |
| `--remove-mod <pattern>` | `overrides/mods/` から一致するファイルを除外（複数指定可） |
| `--remove-project-id <id>` | `manifest.json` の `files` から指定 `projectID` を除外（複数指定可） |
| `--remove-file-id <id>` | `manifest.json` の `files` から指定 `fileID` を除外（複数指定可） |
| `--java <int>` | `manifest.json` の `minecraft.javaVersion` を設定 |
| `--ram <int>` | `manifest.json` の `minecraft.recommendedRam` を設定 |
| `--dry-run` | zip を書き出さずに変更内容のみ表示 |
| `--no-cache` | GitHub ダウンロードキャッシュを無視して再取得 |
