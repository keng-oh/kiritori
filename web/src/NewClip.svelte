<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import ClipLength from './ClipLength.svelte';
  import OverviewSlider from './OverviewSlider.svelte';
  import RangeSlider from './RangeSlider.svelte';
  import * as range from './range';
  import { formatTime, parseTime } from './time';
  import { parseVideoId } from './videoId';
  import { loadYouTube } from './youtube';

  type Values = { url: string; start: string; end: string; title: string };
  const props: Values = $props();
  // 「戻る」で戻ったときは、サーバーが出した値ではなく、履歴に残した値を使う。
  // 表示中の URL へのリンクで開き直したときは、履歴の値が残るブラウザもあるので除く
  // ?. は、テストで使う jsdom に getEntriesByType が無いため
  const navigation = performance.getEntriesByType?.('navigation')[0] as PerformanceNavigationTiming | undefined;
  const saved: Values | null = navigation?.type === 'navigate' ? null : history.state;
  // 初期値はここで一度だけ読み、以後は追わない。untrack は、それが意図だとコンパイラに伝える
  const initial = untrack((): Values => saved ?? props);

  // ---- 入力欄の値 ----
  let url = $state(initial.url);
  let start = $state(initial.start);
  let end = $state(initial.end);
  let title = $state(initial.title);

  // ---- 読み込んだ動画 ----
  let videoId = $state<string | null>(null);
  const loaded = $derived(videoId !== null); // プレーヤーと、それを使う部品を出す
  let duration = $state(0); // 秒。0 は不明
  let auto = false; // 自動で入れた 0 と 30 がまだ触られていない

  // ---- 区間 ----
  // 空欄と読めない値は、どちらも NaN になる
  const startSec = $derived(parseTime(start));
  const endSec = $derived(parseTime(end));
  // 打っている途中は理由（problem）が空でも正しくないことがあるので、判断にはこちらを使う
  const valid = $derived(range.isValid(startSec, endSec));
  // 空欄は NaN ではなく文字列で見分ける。読めない値は、空とみなして書き換えない
  const isBlank = (value: string) => value.trim() === '';

  // 最後に欄を離れたときの値
  let leftStart = $state(initial.start);
  let leftEnd = $state(initial.end);

  // 読めないまま離れた欄。打っている途中の値は含めない（1文字ごとに理由が読み上げられるのを防ぐ）
  const startUnreadable = $derived(!isBlank(start) && isNaN(startSec) && start === leftStart);
  const endUnreadable = $derived(!isBlank(end) && isNaN(endSec) && end === leftEnd);

  // 画面に出す理由
  const problem = $derived.by(() => {
    if (isBlank(start) || isBlank(end)) return '開始と終了を入力してください';
    if (isNaN(startSec) || isNaN(endSec)) {
      return startUnreadable || endUnreadable ? '開始と終了は 1:21:32 の形で入力してください' : '';
    }
    return range.problem(startSec, endSec);
  });

  // ---- 欄を離れたとき ----
  // 読めた値は 1:21:32 の形に直し、読めない値は残す
  function tidy(value: string): string {
    const sec = parseTime(value);
    return isNaN(sec) ? value : formatTime(sec);
  }

  // フォームの change より先に呼ばれるので、直した値が履歴に残る
  function leaveStart() {
    start = leftStart = tidy(start);
  }

  function leaveEnd() {
    end = leftEnd = tidy(end);
  }

  // ---- スライダー ----
  // 区間が正しくない間、つまみと表示範囲は最後に正しかった位置に残す
  let lastValid = $state<{ start: number; end: number } | null>(null);
  let view = $state<range.View | null>(null);
  let viewDuration = 0; // view を決めたときの duration
  const shownView = $derived(view ?? range.initialView(duration));
  const thumbs = $derived(lastValid ?? { start: shownView.min, end: shownView.max });

  // 区間や動画の長さを変えたあとに呼ぶ。正しい区間だけをスライダーに写す。
  // recenter なら必要に応じて表示範囲を取り直す
  function syncSlider(recenter: boolean) {
    if (!valid) return;
    lastValid = { start: startSec, end: endSec };
    if (recenter) {
      view = range.view(startSec, endSec, duration, duration === viewDuration ? view : null);
      viewDuration = duration;
    }
  }
  syncSlider(true);

  // 人が区間を変えた。自動で入れた値は、もう直さない
  function edited(recenter: boolean) {
    auto = false;
    syncSlider(recenter);
  }

  // つまみを動かしている最中は表示範囲を取り直さない。返すのは、実際に採用した値
  function moveStartThumb(value: number): number {
    start = formatTime(range.moveStart(value, endSec));
    edited(false);
    return startSec;
  }

  function moveEndThumb(value: number): number {
    end = formatTime(range.moveEnd(value, startSec));
    edited(false);
    return endSec;
  }

  // 上の段の枠を動かすと、区間も一緒に移る。返すのは、実際に採用した左端
  function moveFrame(min: number): number {
    const moved = range.moveView(min, startSec, endSec, duration);
    start = formatTime(moved.start);
    end = formatTime(moved.end);
    view = moved.view;
    viewDuration = duration;
    edited(false);
    return moved.view.min;
  }

  // ---- 「戻る」への備え ----
  // change と submit で保存し、change が出ないまま離れる場合に pagehide でも保存する。
  // pagehide だけにしないのは、再読み込みでは pagehide での保存が残らないため。
  // スライダーを動かしている間は呼ばない（replaceState の回数を制限するブラウザがある）
  function save() {
    const values: Values = { url, start, end, title };
    // エラー画面の URL は POST 先の /clips で、GET すると 405 になるので、/new に替える
    history.replaceState(values, '', '/new');
  }

  // ---- プレーヤー ----
  let playerEl: HTMLDivElement;
  let apiReady = false;
  let creating = false;
  let player: YT.Player | undefined; // 作った直後はメソッドが無いので、準備ができてから入れる

  onMount(() => {
    loadYouTube().then(() => {
      apiReady = true;
      loadVideo();
    });
  });

  function createPlayer(firstId: string) {
    creating = true;
    const created: YT.Player = new YT.Player(playerEl, {
      host: 'https://www.youtube-nocookie.com',
      videoId: firstId,
      playerVars: { rel: 0, playsinline: 1 },
      events: {
        onReady: () => {
          player = created;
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
    if (isBlank(start) && isBlank(end)) auto = true;
    if (auto) {
      start = formatTime(0);
      end = formatTime(range.endFor(0, 0));
      save();
    }
    syncSlider(true);
    if (player) player.loadVideoById(id);
    else if (!creating) createPlayer(id);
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
      end = formatTime(range.endFor(0, duration));
      save();
    }
    syncSlider(true);
  }

  // ---- ボタン ----
  function setStartHere() {
    if (!player) return;
    start = formatTime(range.startAt(player.getCurrentTime(), duration));
    if (!valid) end = formatTime(range.endFor(startSec, duration));
    edited(true);
    save();
  }

  function setEndHere() {
    if (!player) return;
    end = formatTime(range.endAt(player.getCurrentTime(), duration));
    if (!valid) start = formatTime(range.startFor(endSec));
    edited(true);
    save();
  }

  function seekBy(sec: number) {
    player?.seekTo(Math.max(0, player.getCurrentTime() + sec), true);
  }

  // 枠を離したときに呼ぶ。ここで表示範囲を取り直さないのは、置いた枠が動かないようにするため
  function seekToStart() {
    player?.seekTo(startSec, true);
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
    {#if range.hasOverview(duration)}
      <OverviewSlider view={shownView} total={range.overviewEnd(duration, shownView)} disabled={!valid}
        onMove={moveFrame} onRelease={seekToStart} />
    {/if}
    <RangeSlider view={shownView} start={thumbs.start} end={thumbs.end} disabled={!valid}
      onStartThumbMove={moveStartThumb} onEndThumbMove={moveEndThumb} onThumbRelease={() => syncSlider(true)} />
  </div>
  <div class="times">
    <div>
      <label>開始時間<input type="text" name="start" id="start" autocomplete="off" placeholder="0:00" bind:value={start} oninput={() => edited(true)} onchange={leaveStart} aria-invalid={startUnreadable} required></label>
      <button type="button" id="set-start" hidden={!loaded} onclick={setStartHere}>再生位置を開始にする</button>
    </div>
    <div>
      <label>終了時間<input type="text" name="end" id="end" autocomplete="off" placeholder="0:00" bind:value={end} oninput={() => edited(true)} onchange={leaveEnd} aria-invalid={endUnreadable} required></label>
      <button type="button" id="set-end" hidden={!loaded} onclick={setEndHere}>再生位置を終了にする</button>
    </div>
  </div>
  <p class="hint">長さは1〜60秒です。時間は 1:21:32 のように入力します（秒だけでも入力できます）。</p>
  <ClipLength start={startSec} end={endSec} {problem} {duration} empty={!loaded && isBlank(start) && isBlank(end)} />
  <button type="button" id="preview" hidden={!loaded} onclick={preview}>この範囲をプレビュー</button>
  <label>クリップのタイトル
    <input type="text" name="title" maxlength="100" bind:value={title} required>
  </label>
  <button type="submit" class="button submit">クリップを作成してリンクを発行</button>
</form>
