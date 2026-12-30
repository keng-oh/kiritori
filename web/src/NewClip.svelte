<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import ClipLength from './ClipLength.svelte';
  import RangeSlider from './RangeSlider.svelte';
  import * as range from './range';
  import { parseVideoId } from './videoId';
  import { loadYouTube } from './youtube';

  type Values = { url: string; start: string; end: string; title: string };
  const props: Values = $props();
  // 「戻る」で戻ったときは、サーバーが出した値ではなく、履歴に残した値を使う。
  // 表示中の URL へのリンクで開き直したときは、履歴の値が残るブラウザもあるので除く
  const navigation = performance.getEntriesByType?.('navigation')[0] as PerformanceNavigationTiming | undefined;
  const saved: Values | null = navigation?.type === 'navigate' ? null : history.state;
  const initial = untrack((): Values => saved ?? props);

  // ---- 入力欄の値 ----
  // 開始と終了は、数値の入力欄を bind すると number になり、空欄は null になる
  type Seconds = string | number | null;
  let url = $state(initial.url);
  let start = $state<Seconds>(initial.start);
  let end = $state<Seconds>(initial.end);
  let title = $state(initial.title);

  // ---- 読み込んだ動画 ----
  let videoId = $state<string | null>(null);
  const loaded = $derived(videoId !== null); // プレーヤーと、それを使う部品を出す
  let duration = $state(0); // 秒。0 は不明
  let auto = false; // 自動で入れた 0 と 30 がまだ触られていない

  // ---- 区間 ----
  // Number('') は 0 になるので、空欄は NaN にする
  const toNumber = (v: Seconds) => (v === null || v === '' ? NaN : Number(v));
  const startSec = $derived(toNumber(start));
  const endSec = $derived(toNumber(end));
  const problem = $derived(range.problem(startSec, endSec));

  // ---- スライダー ----
  // 区間が正しくない間、つまみと表示範囲は最後に正しかった位置に残す
  let lastValid = $state<{ start: number; end: number } | null>(null);
  let view = $state<range.View | null>(null);
  let viewDuration = 0; // view を決めたときの duration
  const shownView = $derived(view ?? range.initialView(duration));
  const thumbs = $derived(lastValid ?? { start: shownView.min, end: shownView.max });

  // 区間や動画の長さを変えたあとに呼ぶ。recenter なら必要に応じて表示範囲を取り直す
  function follow(recenter: boolean) {
    if (problem) return;
    lastValid = { start: startSec, end: endSec };
    if (recenter) {
      view = range.view(startSec, endSec, duration, duration === viewDuration ? view : null);
      viewDuration = duration;
    }
  }
  follow(true);

  // 入力欄やボタンで値を決めた
  function edited() {
    auto = false;
    follow(true);
  }

  // ---- 「戻る」への備え ----
  // スライダーを動かしている間は呼ばない（replaceState の回数を制限するブラウザがある）
  function save() {
    const values: Values = { url, start: String(start ?? ''), end: String(end ?? ''), title };
    history.replaceState(values, '');
  }

  // ---- プレーヤー ----
  let playerEl: HTMLDivElement;
  let apiReady = false;
  let created: YT.Player | undefined;
  let player: YT.Player | undefined; // 準備ができた created。それまではメソッドが無い

  onMount(() => {
    loadYouTube().then(() => {
      apiReady = true;
      loadVideo();
    });
  });

  function createPlayer(firstId: string): YT.Player {
    return new YT.Player(playerEl, {
      host: 'https://www.youtube-nocookie.com',
      videoId: firstId,
      playerVars: { rel: 0, playsinline: 1 },
      events: {
        onReady: () => {
          player = created!;
          // 準備を待つ間に URL が替わっていたら、最後の動画を読み込む
          if (videoId !== firstId) player.loadVideoById(videoId!);
          else readDuration();
        },
        onStateChange: readDuration,
      },
    });
  }

  function loadVideo() {
    const id = parseVideoId(url);
    if (!id || id === videoId || !apiReady) return;
    videoId = id;
    duration = 0;
    if (isNaN(startSec) && isNaN(endSec)) auto = true;
    if (auto) {
      start = 0;
      end = range.endFor(0, 0);
      save();
    }
    follow(true);
    if (player) player.loadVideoById(id);
    else if (!created) created = createPlayer(id);
  }

  // 自動入力などで input が出ないと bind した値が古いままなので、入力欄から読み直す
  function urlChanged(e: Event & { currentTarget: HTMLInputElement }) {
    url = e.currentTarget.value;
    loadVideo();
  }

  function readDuration() {
    if (!player) return;
    const d = Math.floor(player.getDuration());
    // 0 はまだ分からないだけ（プレビューで読み直した直後など）なので、前の値を保つ
    if (!d || d === duration) return;
    duration = d;
    if (auto) {
      end = range.endFor(0, duration);
      save();
    }
    follow(true);
  }

  // ---- ボタン ----
  function setStartHere() {
    if (!player) return;
    start = range.startAt(player.getCurrentTime(), duration);
    if (!range.isValid(startSec, endSec)) end = range.endFor(startSec, duration);
    edited();
    save();
  }

  function setEndHere() {
    if (!player) return;
    end = range.endAt(player.getCurrentTime(), duration);
    if (!range.isValid(startSec, endSec)) start = range.startFor(endSec);
    edited();
    save();
  }

  function seekBy(sec: number) {
    player?.seekTo(Math.max(0, player.getCurrentTime() + sec), true);
  }

  function togglePlay() {
    if (!player) return;
    if (player.getPlayerState() === YT.PlayerState.PLAYING) player.pauseVideo();
    else player.playVideo();
  }

  function preview() {
    if (!player || isNaN(startSec) || isNaN(endSec) || endSec <= startSec) return;
    player.loadVideoById({ videoId: videoId!, startSeconds: startSec, endSeconds: endSec });
  }
</script>

<!-- 入力欄にいるまま「戻る」などで移ると change が出ないので、ページを離れるときにも保存する -->
<svelte:window onpagehide={save} />

<form method="post" action="/clips" id="clip-form" onchange={save} onsubmit={save}>
  <label>YouTubeのURL
    <input type="text" name="url" id="url" bind:value={url} oninput={loadVideo} onchange={urlChanged} placeholder="https://www.youtube.com/watch?v=..." required>
  </label>
  <div id="player-wrap" hidden={!loaded}><div id="player" bind:this={playerEl}></div></div>
  <div class="controls">
    <button type="button" id="back5" hidden={!loaded} onclick={() => seekBy(-5)}>5秒戻す</button>
    <button type="button" id="play" hidden={!loaded} onclick={togglePlay}>再生 / 一時停止</button>
    <button type="button" id="forward5" hidden={!loaded} onclick={() => seekBy(5)}>5秒進む</button>
  </div>
  <div hidden={!loaded}>
    <RangeSlider view={shownView} start={thumbs.start} end={thumbs.end} disabled={problem !== ''}
      onStart={(value) => {
        start = range.moveStart(value, endSec);
        auto = false;
        follow(false);
        return startSec;
      }}
      onEnd={(value) => {
        end = range.moveEnd(value, startSec);
        auto = false;
        follow(false);
        return endSec;
      }}
      onRelease={() => follow(true)} />
  </div>
  <div class="times">
    <div>
      <label>開始（秒）<input type="number" name="start" id="start" min="0" bind:value={start} oninput={edited} required></label>
      <button type="button" id="set-start" hidden={!loaded} onclick={setStartHere}>再生位置を開始にする</button>
    </div>
    <div>
      <label>終了（秒）<input type="number" name="end" id="end" min="1" bind:value={end} oninput={edited} required></label>
      <button type="button" id="set-end" hidden={!loaded} onclick={setEndHere}>再生位置を終了にする</button>
    </div>
  </div>
  <p class="hint">長さは1〜60秒です。</p>
  <ClipLength start={startSec} end={endSec} {problem} {duration} empty={!loaded && isNaN(startSec) && isNaN(endSec)} />
  <button type="button" id="preview" hidden={!loaded} onclick={preview}>この範囲をプレビュー</button>
  <label>クリップのタイトル
    <input type="text" name="title" maxlength="100" bind:value={title} required>
  </label>
  <button type="submit" class="button submit">クリップを作成してリンクを発行</button>
</form>
