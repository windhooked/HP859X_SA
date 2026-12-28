import { AUDIO_RATE, fromReception, SampleReader } from './sa/reception';
import type { Points } from './sa/spectrum';
import type { Decoded, DecodeKind, DigitalResult, Reception } from './sa/types';

const HISTORY = 400;
/** measurements to average, about a second */
const RESULTS = 5;
/** decoded messages to keep */
const DECODED = 2000;
/** seconds of sound kept ready, against gaps */
const LEAD = 0.25;
/** beyond this the sound would lag behind, so some is left out */
const MAX_LEAD = 0.5;

/** What the radio receiver sends to the page. */
export class Radio {
	heard = $state.raw<Reception | null>(null);
	/** the last spectra, newest last; replaced each time */
	history = $state.raw<Points[]>([]);
	hover = $state<number | null>(null);
	/** the last measurements of one digital signal, newest last; replaced each time */
	digital = $state.raw<DigitalResult[]>([]);
	/** decoded messages, newest last; replaced each time */
	decoded = $state.raw<Decoded[]>([]);
	/** what the page shows of them */
	kind = $state<DecodeKind>('sensors');
	/** the satellite that the page shows, if not the one that is followed */
	satellite = $state<number | null>(null);
	/** which passes to list */
	passSearch = $state('');

	playing = $state(false);
	volume = $state(0.7);
	#context: AudioContext | null = null;
	#gain: GainNode | null = null;
	#stop: AbortController | null = null;
	/** when the sound so far ends, on the context's clock */
	#end = 0;

	feed(r: Reception) {
		this.heard = r;
		this.history = [...this.history.slice(1 - HISTORY), fromReception(r)];
	}

	measured(d: DigitalResult) {
		const same = this.digital.filter((o) => o.listenHz === d.listenHz && o.modulation === d.modulation);
		this.digital = [...same.slice(1 - RESULTS), d];
	}

	addDecoded(list: Decoded[]) {
		this.decoded = [...this.decoded, ...list].slice(-DECODED);
	}

	clear() {
		this.digital = [];
		this.heard = null;
		this.history = [];
	}

	setVolume(v: number) {
		this.volume = v;
		if (this.#gain) this.#gain.gain.value = v;
	}

	/** Plays the sound. Browsers allow that only after a click. */
	play() {
		if (this.playing) return;
		this.playing = true;
		this.#context ??= new AudioContext();
		if (!this.#gain) {
			this.#gain = this.#context.createGain();
			this.#gain.connect(this.#context.destination);
		}
		this.setVolume(this.volume);
		void this.#context.resume();
		this.#stop = new AbortController();
		void this.#follow(this.#stop.signal);
	}

	pause() {
		this.playing = false;
		this.#stop?.abort();
		void this.#context?.suspend();
	}

	async #follow(signal: AbortSignal) {
		while (!signal.aborted) {
			try {
				const r = await fetch('/api/receiver/audio', { signal });
				if (!r.ok || !r.body) throw new Error();
				const samples = new SampleReader();
				const stream = r.body.getReader();
				for (;;) {
					const { done, value } = await stream.read();
					if (done) break;
					if (!signal.aborted) this.#schedule(samples.read(value));
				}
			} catch {
				/* saweb is gone, or the user stopped it */
			}
			if (!signal.aborted) await new Promise((r) => setTimeout(r, 1000));
		}
	}

	// AudioWorklet would be the usual way, but browsers refuse it to pages from
	// another computer without https.
	#schedule(samples: Float32Array<ArrayBuffer>) {
		const c = this.#context!;
		if (samples.length === 0) return;
		if (this.#end < c.currentTime) this.#end = c.currentTime + LEAD;
		if (this.#end > c.currentTime + MAX_LEAD) return;
		const buffer = c.createBuffer(1, samples.length, AUDIO_RATE);
		buffer.copyToChannel(samples, 0);
		const source = c.createBufferSource();
		source.buffer = buffer;
		source.connect(this.#gain!);
		source.start(this.#end);
		this.#end += buffer.duration;
	}
}
