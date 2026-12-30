import { mount } from 'svelte';
import NewClip from './NewClip.svelte';

const target = document.getElementById('new-clip')!;
// URL を data-url にしないのは、html/template が名前に url を含む属性を URL とみなして書き換えるため
const { video: url = '', start = '', end = '', title = '' } = target.dataset;
mount(NewClip, { target, props: { url, start, end, title } });
