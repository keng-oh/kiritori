import { loadYouTube } from './youtube';

const el = document.getElementById('player')!;
// el は YT.Player が iframe に置き換えるので、先に読んでおく
const videoId = el.dataset.videoId!;
const start = Number(el.dataset.start);
const end = Number(el.dataset.end);
const viewURL = `/c/${el.dataset.clipId}/view`;
let viewSent = false;

function onStateChange(e: YT.OnStateChangeEvent) {
  if (viewSent || e.data !== YT.PlayerState.PLAYING) return;
  viewSent = true;
  // 失敗しても再生の邪魔をせず、再送もしない
  fetch(viewURL, { method: 'POST', keepalive: true }).catch(() => {});
}

loadYouTube().then(() => {
  new YT.Player('player', {
    host: 'https://www.youtube-nocookie.com',
    videoId,
    playerVars: { start, end, rel: 0, playsinline: 1 },
    events: { onStateChange },
  });
});
