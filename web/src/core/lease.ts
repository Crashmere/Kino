// Same-origin playback lease across browser tabs (mirrors Lilt lease contract).
// Prevents dual tabs from competing over progress persistence or opening duplicate RTX 3070 transcodes.

const CHANNEL_NAME = 'kino-playback-lease-v1';
const TAB_ID = `tab_${Math.random().toString(36).slice(2, 10)}_${Date.now()}`;

interface LeaseMessage {
  type: 'claim';
  tabId: string;
  workTitle: string;
  ts: number;
}

export class PlaybackLease {
  private channel: BroadcastChannel | null = null;
  private onYield: (otherTitle: string) => void;

  constructor(onYield: (otherTitle: string) => void) {
    this.onYield = onYield;
    if (typeof BroadcastChannel !== 'undefined') {
      this.channel = new BroadcastChannel(CHANNEL_NAME);
      this.channel.onmessage = (ev: MessageEvent<LeaseMessage>) => {
        if (ev.data?.type === 'claim' && ev.data.tabId !== TAB_ID) {
          this.onYield(ev.data.workTitle);
        }
      };
    }
  }

  claim(workTitle: string) {
    this.channel?.postMessage({
      type: 'claim',
      tabId: TAB_ID,
      workTitle,
      ts: Date.now(),
    } satisfies LeaseMessage);
  }

  close() {
    this.channel?.close();
    this.channel = null;
  }
}
