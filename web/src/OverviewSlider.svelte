<script lang="ts">
  import type * as range from './range';
  import { formatTime } from './time';

  type Props = {
    view: range.View; // 下の段に表示している範囲。枠で示す
    total: number; // バー全体の終わり（秒）
    disabled: boolean;
    // 枠が動いたときに呼ぶ。実際に採用した左端を返してもらう
    onMove: (min: number) => number;
    onRelease: () => void;
  };
  let { view, total, disabled, onMove, onRelease }: Props = $props();

  const width = $derived(view.max - view.min);

  function drag(input: HTMLInputElement) {
    // 端で止まっている間は値が変わらず画面が更新されないので、つまみへ直接書き戻す
    input.value = String(onMove(Number(input.value)));
  }
</script>

<div class="overview" style:--frame={String(width / total)}>
  <!-- value が先だと古い max で切り詰められるので、min → max → value の順に書く。
       autocomplete="off" は RangeSlider と同じ理由 -->
  <input type="range" id="overview-slider" step="1" autocomplete="off" aria-label="表示する範囲"
    min="0" max={total - width} value={view.min} aria-valuetext="{formatTime(view.min)} から {formatTime(view.max)}" {disabled}
    oninput={(e) => drag(e.currentTarget)} onchange={onRelease}>
</div>
<div class="range-ends"><span id="overview-min">{formatTime(0)}</span><span>動画全体</span><span id="overview-max">{formatTime(total)}</span></div>
