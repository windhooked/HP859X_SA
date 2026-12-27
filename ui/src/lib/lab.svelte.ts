import { api } from './api';
import { DEFAULT_BANDS, type BandLabel } from './sa/bands';
import { parseFormula, type Formula } from './sa/formula';
import { Hold } from './sa/hold';
import { checkLimits, type LimitLine } from './sa/limits';
import { findPeaks, highest } from './sa/peaks';
import { readRecording, type Recording } from './sa/recording';
import { fromScan, fromTrace, indexAt, lastX, resample, xAt, type Spectrum } from './sa/spectrum';
import { Radio } from './radio.svelte';
import type { Change, ReceiverChange, Decoded, DigitalResult, Reception, Scan, ScanPart, ScanRequest, ServerState, Trace } from './sa/types';

export type Source = 'live' | 'scan' | 'recording';
export type TraceName = 'live' | 'max' | 'min' | 'average' | 'reference';

export const TRACE_LABELS: Record<TraceName, string> = {
	live: 'Live',
	max: 'Max hold',
	min: 'Min hold',
	average: 'Average',
	reference: 'Reference'
};

/** The names that formulas use. */
export const FORMULA_NAMES: Record<TraceName, string> = {
	live: 'A',
	max: 'Max',
	min: 'Min',
	average: 'Avg',
	reference: 'R'
};

export interface Marker {
	id: number;
	/** Hz, or seconds in zero span */
	x: number;
	/** follows the highest point */
	tracks: boolean;
}

export interface LimitSet {
	name: string;
	lines: LimitLine[];
}

const HISTORY = 400;
const MAX_MARKERS = 6;

/** Everything on the page: what the server sends, and what the user chose. */
class Lab {
	/** null until the server has answered */
	server = $state.raw<ServerState | null>(null);
	online = $state(false);
	/** the last thing that went wrong with something the user did */
	problem = $state('');

	/** which instrument the page shows */
	showing = $state<'analyzer' | 'receiver'>('analyzer');
	readonly radio = new Radio();

	source = $state<Source>('live');
	/** what the spectrum display shows as its first trace */
	current = $state.raw<Spectrum | null>(null);
	/** the last sweeps, newest last; replaced on every sweep */
	history = $state.raw<Spectrum[]>([]);

	#hold = new Hold();
	#holdVersion = $state(0);
	averageCount = $state(20);
	/** the trace that markers, peaks, limits and measurements read */
	readFrom = $state<Exclude<TraceName, 'reference'>>('live');
	shown = $state<Record<TraceName, boolean>>({ live: true, max: false, min: false, average: false, reference: true });
	reference = $state.raw<{ name: string; spectrum: Spectrum } | null>(null);

	formulaText = $state('A - R');
	formulaOn = $state(false);

	markers = $state<Marker[]>([]);
	/** the marker that the others are measured from, or null */
	deltaFrom = $state<number | null>(null);
	threshold = $state(-75);
	excursion = $state(6);

	limits = $state.raw<LimitSet | null>(null);
	bands = $state.raw<BandLabel[]>(DEFAULT_BANDS);
	showBands = $state(true);

	/** where the pointer is, on the x axis */
	hover = $state<number | null>(null);
	/** the part of the x axis on display, or null for all of it */
	view = $state.raw<[number, number] | null>(null);
	/** highlighted by the measurement in use */
	highlight = $state.raw<{ from: number; to: number } | null>(null);

	recording = $state.raw<Recording | null>(null);
	position = $state(0);
	playing = $state(false);
	speed = $state(1);
	loading = $state(false);

	connected = $derived(this.online && this.server?.connected === true);
	/** whether settings can be changed now */
	ready = $derived(this.connected && !this.server?.released && !this.server?.scan);

	/** The traces to draw; every one has the points of current. */
	traces = $derived.by(() => {
		const s = this.current;
		const out: Partial<Record<TraceName, ArrayLike<number>>> = {};
		if (!s) return out;
		void this.#holdVersion;
		if (this.source !== 'scan' && this.#hold.sweeps > 0) {
			if (this.shown.max) out.max = this.#hold.max.slice();
			if (this.shown.min) out.min = this.#hold.min.slice();
			if (this.shown.average) out.average = this.#hold.average.slice();
		}
		if (this.shown.reference && this.reference) out.reference = resample(this.reference.spectrum, s);
		if (this.shown.live) out.live = s.levels;
		return out;
	});

	sweepsHeld = $derived.by(() => (void this.#holdVersion, this.#hold.sweeps));

	/** The compiled formula, or what is wrong with it. */
	#formula = $derived.by((): Formula | string => {
		try {
			return parseFormula(this.formulaText, Object.values(FORMULA_NAMES));
		} catch (e) {
			return (e as Error).message;
		}
	});

	/** The math trace, or what is wrong with it, or null when it is off. */
	math = $derived.by((): Spectrum | string | null => {
		const s = this.current;
		if (!this.formulaOn || !s) return null;
		if (typeof this.#formula === 'string') return this.#formula;
		void this.#holdVersion;
		const held = this.source !== 'scan' && this.#hold.sweeps > 0 ? this.#hold : null;
		try {
			const v = this.#formula({
				A: s.levels,
				Max: held?.max,
				Min: held?.min,
				Avg: held?.average,
				R: this.reference ? resample(this.reference.spectrum, s) : undefined
			});
			return { ...s, levels: typeof v === 'number' ? new Float64Array(s.levels.length).fill(v) : v };
		} catch (e) {
			return (e as Error).message;
		}
	});

	/** The trace that readings are taken from. */
	measured = $derived.by((): Spectrum | null => {
		const s = this.current;
		void this.#holdVersion;
		if (!s || this.readFrom === 'live' || this.source === 'scan' || this.#hold.sweeps === 0) return s;
		return { ...s, levels: this.#hold[this.readFrom].slice() };
	});

	peaks = $derived(this.measured ? findPeaks(this.measured, this.threshold, this.excursion) : []);

	limitResult = $derived(
		this.measured && this.limits ? checkLimits(this.measured, this.limits.lines) : null
	);

	markerReadings = $derived.by(() => {
		const s = this.measured;
		if (!s) return [];
		const top = this.markers.some((m) => m.tracks) ? highest(s.levels) : 0;
		return this.markers.map((m, i) => {
			const inside = m.tracks || (m.x >= s.x0 - s.dx / 2 && m.x <= lastX(s) + s.dx / 2);
			const at = m.tracks ? top : indexAt(s, m.x);
			return { ...m, number: i + 1, x: m.tracks ? xAt(s, at) : m.x, at, level: inside ? s.levels[at] : NaN };
		});
	});

	// --- server ---------------------------------------------------------------

	/** Follows the server's events until the returned function is called. */
	connect(): () => void {
		const events = new EventSource('/api/events');
		const on = <T>(name: string, handle: (v: T) => void) =>
			events.addEventListener(name, (e) => handle(JSON.parse((e as MessageEvent).data)));
		on<ServerState>('state', (s) => {
			this.online = true;
			const scanned = this.server?.scan && !s.scan;
			this.server = s;
			if (scanned && this.source === 'scan') void this.showLastScan();
		});
		on<Trace>('trace', (t) => {
			if (this.source === 'live') this.#feed(fromTrace(t));
		});
		on<Reception>('receiver', (r) => this.radio.feed(r));
		on<DigitalResult>('digital', (d) => this.radio.measured(d));
		on<Decoded[]>('decoded', (list) => this.radio.addDecoded(list));
		// The server begins with the messages so far, also after a lost connection.
		events.onopen = () => (this.radio.decoded = []);
		on<ScanPart>('scan', (p) => this.#scanPart(p));
		events.onerror = () => (this.online = false);
		return () => events.close();
	}

	/** Runs an action and shows what went wrong, if anything did. */
	async try(action: () => Promise<unknown>): Promise<boolean> {
		try {
			this.problem = '';
			await action();
			return true;
		} catch (e) {
			this.problem = (e as Error).message;
			return false;
		}
	}

	set = (change: Change) => this.try(() => api.post('settings', change));
	receive = (change: ReceiverChange) => this.try(() => api.post('receiver', change));

	// --- traces ---------------------------------------------------------------

	#feed(s: Spectrum) {
		const before = this.current;
		if (before && (before.x0 !== s.x0 || before.dx !== s.dx || before.kind !== s.kind)) this.view = null;
		this.current = s;
		this.history = [...this.history.slice(1 - HISTORY), s];
		this.#hold.add(s, this.averageCount);
		this.#holdVersion++;
	}

	clearHold() {
		this.#hold.reset();
		this.#holdVersion++;
	}

	#leave() {
		this.playing = false;
		this.view = null;
		this.current = null;
		this.history = [];
		this.clearHold();
	}

	showLive() {
		if (this.source === 'live') return;
		this.#leave();
		this.recording = null;
		this.source = 'live';
	}

	setReference(name: string, s: Spectrum | null = this.current) {
		if (!s) return;
		this.reference = { name, spectrum: { ...s, levels: Float64Array.from(s.levels) } };
		this.shown.reference = true;
	}

	// --- markers --------------------------------------------------------------

	#markerId = 0;

	addMarker(x: number, tracks = false) {
		if (this.markers.length >= MAX_MARKERS) this.markers.shift();
		this.markers.push({ id: ++this.#markerId, x, tracks });
	}

	removeMarker(id: number) {
		this.markers = this.markers.filter((m) => m.id !== id);
		if (this.deltaFrom === id) this.deltaFrom = null;
	}

	// --- scans ----------------------------------------------------------------

	startScan(r: ScanRequest) {
		return this.try(async () => {
			const settings = this.server?.settings;
			if (!settings) return;
			await api.post('scan', r);
			this.#leave();
			this.recording = null;
			this.source = 'scan';
			const stepHz = (r.stopHz - r.startHz) / (r.sweeps * 400);
			this.current = {
				...fromScan({ startHz: r.startHz, stepHz, t: Date.now(), settings, levels: [] }),
				levels: new Float64Array(r.sweeps * 400 + 1).fill(NaN),
				settings: { ...settings, rbwHz: r.rbwHz || settings.rbwHz }
			};
		});
	}

	#scanPart(p: ScanPart) {
		if (this.source !== 'scan' || !this.current) return;
		const levels = Float64Array.from(this.current.levels);
		if (p.first + p.levels.length > levels.length) return;
		levels.set(p.levels, p.first);
		this.current = { ...this.current, levels };
	}

	async showLastScan() {
		const scan = await api.lastScan().catch(() => null);
		if (scan) this.showScan(scan);
	}

	showScan(scan: Scan) {
		const view = this.source === 'scan' ? this.view : null;
		this.#leave();
		this.recording = null;
		this.source = 'scan';
		this.view = view;
		this.current = fromScan(scan);
	}

	// --- recordings -----------------------------------------------------------

	openRecording(name: string) {
		return this.try(async () => {
			this.loading = true;
			try {
				const r = await readRecording(name, api.recording(name));
				if (r.sweeps.length === 0) throw new Error('This recording has no sweeps');
				this.#leave();
				this.recording = r;
				this.source = 'recording';
				this.seek(0);
			} finally {
				this.loading = false;
			}
		});
	}

	/** Shows sweep i with the history before it, as if it had just come in. */
	seek(i: number) {
		const all = this.recording?.sweeps;
		if (!all) return;
		this.position = Math.min(Math.max(Math.round(i), 0), all.length - 1);
		const view = this.view;
		this.clearHold();
		this.history = all.slice(Math.max(0, this.position + 1 - HISTORY), this.position + 1);
		for (const s of this.history) this.#hold.add(s, this.averageCount);
		this.#holdVersion++;
		const before = this.current;
		this.current = all[this.position];
		this.view = before && before.x0 === this.current.x0 && before.dx === this.current.dx ? view : null;
	}

	/** Plays the sweeps due after ms of real time; returns the time not used. */
	advance(ms: number): number {
		const all = this.recording?.sweeps;
		if (!all) return 0;
		let left = ms;
		while (this.position + 1 < all.length) {
			// Pauses in the recording are cut to a second.
			const gap = Math.min(all[this.position + 1].t - all[this.position].t, 1000) / this.speed;
			if (gap > left) return left;
			left -= gap;
			this.position++;
			this.#feed(all[this.position]);
		}
		this.playing = false;
		return 0;
	}
}

export const lab = new Lab();
