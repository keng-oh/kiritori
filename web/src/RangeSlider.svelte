<script lang="ts">
  import type * as range from './range';
  import { formatTime } from './time';

  type Props = {
    view: range.View;
    start: number;
    end: number;
    disabled: boolean;
    // つまみが動いたときに呼ぶ。実際に採用した値を返してもらう
    onStartThumbMove: (value: number) => number;
    onEndThumbMove: (value: number) => number;
    onThumbRelease: () => void;
  };
  let { view, start, end, disabled, onStartThumbMove, onEndThumbMove, onThumbRelease }: Props = $props();

  const ratio = (v: number) => Math.max(0, Math.min(1, (v - view.min) / (view.max - view.min)));

  function drag(input: HTMLInputElement, move: (value: number) => number) {
    // 60 秒や 1 秒で止まっている間は値が変わらず画面が更新されないので、つまみへ直接書き戻す
    input.value = String(move(Number(input.value)));
  }
</script>

<div class="slider" id="slider" style:--from={String(ratio(start))} style:--to={String(ratio(end))}>
  <!-- value が先だと古い max で切り詰められるので、min → max → value の順に書く。
       autocomplete="off" が無いと、「戻る」で Chromium が値を復元するとき、後から出る上の段の分だけずれて別のつまみに入る。
       front: つまみが右端で重なっても開始側をつかめるようにする -->
  <input type="range" id="start-slider" step="1" autocomplete="off" aria-label="開始" class={{ front: start > (view.min + view.max) / 2 }}
    min={view.min} max={view.max} value={start} aria-valuetext={formatTime(start)} {disabled}
    oninput={(e) => drag(e.currentTarget, onStartThumbMove)} onchange={onThumbRelease}>
  <input type="range" id="end-slider" step="1" autocomplete="off" aria-label="終了"
    min={view.min} max={view.max} value={end} aria-valuetext={formatTime(end)} {disabled}
    oninput={(e) => drag(e.currentTarget, onEndThumbMove)} onchange={onThumbRelease}>
</div>
<div class="range-ends"><span id="view-min">{formatTime(view.min)}</span><span>細かく調整</span><span id="view-max">{formatTime(view.max)}</span></div>
