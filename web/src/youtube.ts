declare global {
  interface Window {
    onYouTubeIframeAPIReady?: () => void;
  }
}

/** YouTube の IFrame Player API を読み込み、YT が使えるようになったら解決する。 */
export function loadYouTube(): Promise<void> {
  return new Promise((resolve) => {
    window.onYouTubeIframeAPIReady = () => resolve();
    const script = document.createElement('script');
    script.src = 'https://www.youtube.com/iframe_api';
    document.head.appendChild(script);
  });
}
