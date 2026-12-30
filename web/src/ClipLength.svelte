<script lang="ts">
  type Props = {
    start: number; // 空欄と読めない値は NaN
    end: number;
    problem: string;
    duration: number;
    empty: boolean; // 何も出さない
  };
  let { start, end, problem, duration, empty }: Props = $props();

  const seconds = $derived(Number.isInteger(start) && Number.isInteger(end) && start >= 0 ? `${end - start}秒` : '');
  const tooLong = $derived(duration > 0 && end > duration);
  // 表示する文が変わるときだけ変わる、{#key} 用の値
  const renderKey = $derived(empty ? '' : `${seconds}/${problem}/${tooLong}`);
</script>

<!-- aria-live なので、文が変わるときは丸ごと作り直して全体を読み上げさせ、変わらないときは触らない。
     中を 1 行に詰めているのは、改行や字下げが文の中の空白になるため -->
<p id="length" aria-live="polite">
  {#key renderKey}
    {#if !empty}切り抜きの長さ: {#if seconds}<span class="seconds">{seconds}</span>{:else}-{/if}{#if problem}<span class="error">（{problem}）</span>{/if}{#if tooLong}<span class="error">（動画の長さを超えています）</span>{/if}{/if}
  {/key}
</p>
