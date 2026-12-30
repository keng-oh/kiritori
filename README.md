# キリトリ (kiritori)

YouTube動画の好きな場面を時間指定でクリップし、リンクで共有するWebサービス。
動画は保存せず、動画ID・開始/終了秒・タイトルだけを保存する。再生はYouTube公式の埋め込みプレーヤー。

## 方針

- Go（標準ライブラリ中心）+ PostgreSQL、画面はSSR（`html/template`）。操作で画面が変わる部品は Svelte、画面を持たない処理は TypeScript
- クリップは最長60秒、時間は整数秒
- 匿名でも作成できるが、編集・削除・一覧/ランキング掲載はログイン（Googleのみ）ユーザーのクリップのみ
- 匿名クリップは30日間再生されなければ自動削除
- ランキングは総視聴回数と直近7日の再生数（ホット）
- 将来Twitch Clipにも対応するため、`clips.platform` / `source_id` で動画ソースを抽象化する

## 開発

必要なもの: Go（版は `go.mod`）、Docker（開発用 DB）、Node.js 26（版は `.node-version`。npm を含む）。
Node.js は JS のビルドとテストにだけ使う。ビルドした実行ファイルは Node.js の無い環境で動く。

```
cp .env.example .env   # 初回のみ。POSTGRES_PASSWORD を変更し、DATABASE_URL も揃える
docker compose up -d   # PostgreSQL 起動（ホスト側ポートは POSTGRES_PORT、既定 5433）
set -a; . ./.env; set +a
make run               # JS をビルドして起動。起動時に migration を自動適用。http://localhost:8080
make build             # JS をビルドし、bin/kiritori に埋め込む
make js                # JS だけをビルド（web/static/dist/。コミットしない）
make test              # Go のテスト。DATABASE_URL があればDB統合テストも実行
make test-js           # ブラウザ側の型の検査とテスト
make check             # CIと同じチェック（gofmt・go vet・JS のビルド・テスト・test-js）
```

環境変数は `.env.example` を参照。

### Google ログイン（任意）

`GOOGLE_CLIENT_ID` を設定したときだけログイン機能が有効になる（未設定なら `/login` は 404 で、ヘッダーにも出ない）。
取得するのは Google の `sub`（識別子）だけで、氏名・メールアドレスは要求も保存もしない。
登録時に表示名 `ユーザー` と固有 ID が自動で付き（`ユーザー#a3f9k2`）、表示名はヘッダーの「表示名」から後で変えられる。

1. [Google Cloud Console](https://console.cloud.google.com/) で OAuth 同意画面を作り、公開状態は「テスト」のまま、自分をテストユーザーに追加する
2. 「認証情報」から OAuth クライアント ID（種類: ウェブアプリケーション）を作る
3. 「承認済みのリダイレクト URI」に `http://localhost:8080/auth/callback` を登録する
4. `.env` に `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` を書き、`KIRITORI_BASE_URL=http://localhost:8080` を設定する

`KIRITORI_BASE_URL` に `/auth/callback` を足したものがリダイレクト URI になる。クライアントシークレットはコミットしない。

### 再生数と信頼するプロキシ

再生が始まったときに 1 回数える。同じ訪問者（IP + ブラウザの User-Agent）の再生は、同じクリップにつき 1 日（JST）1 回まで。IP と User-Agent は保存しない。

リバースプロキシや Cloudflare の後ろで動かすときは、`KIRITORI_TRUSTED_PROXIES` にプロキシのアドレス範囲を CIDR のカンマ区切りで書く（例: `127.0.0.1/32,::1/128`）。
ここに含まれる接続元から届いた `X-Forwarded-For` だけを訪問者の IP の判定に使う。未設定ならヘッダーは読まず、値の形式が不正なら起動時にエラーで終了する。

- アプリまでの間にある**すべての**プロキシの範囲を書く。Cloudflare → リバースプロキシ → アプリなら、リバースプロキシと Cloudflare の両方。Cloudflare Tunnel がアプリに直接つながるなら、Tunnel だけ
- プロキシのアドレスだけに絞り、訪問者を含む範囲（LAN 全体など）は書かない。その範囲の人は IP を偽装できる
- プロキシ側で、接続元の IP を `X-Forwarded-For` の末尾に足すように設定する（nginx なら `$proxy_add_x_forwarded_for`）。足さないプロキシを書くと、訪問者が付けた値がそのまま使われ、IP を偽装できる
- 未設定のままプロキシの後ろに置くと、全員が同じ IP に見えて再生数が少なく出る

## 構成

```
cmd/kiritori/   エントリポイント
internal/       server, store, auth, youtube(oEmbed), jobs
migrations/     SQLマイグレーション
web/            templates, static, src（Svelte / TypeScript）
```
