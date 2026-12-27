import type { Points } from './spectrum';
import { digitalWidth } from './digital';
import type { Mode, Reception, ReceiverSettings } from './types';

export const LOWEST_DB = -127.5;
export const STEP_DB = 0.5;
export const AUDIO_RATE = 48_000;
export const SQUELCH_OFF = -200;
/** where the sound of a sideband begins; see pkg/sdr */
const SIDEBAND_LOW_HZ = 200;
const PAGER_WIDTH_HZ = 16e3;

/** What each mode's bandwidth can be, and the steps to tune in. See pkg/sdr. */
export const MODES: Record<Mode, { name: string; min: number; max: number; stepHz: number }> = {
	AM: { name: 'AM', min: 2e3, max: 20e3, stepHz: 1e3 },
	NFM: { name: 'FM, narrow (radios)', min: 5e3, max: 30e3, stepHz: 500 },
	WFM: { name: 'FM, wide (stations)', min: 100e3, max: 220e3, stepHz: 50e3 },
	USB: { name: 'Upper sideband', min: 300, max: 6e3, stepHz: 10 },
	LSB: { name: 'Lower sideband', min: 300, max: 6e3, stepHz: 10 }
};

export function fromReception(r: Reception): Points {
	const bytes = atob(r.spectrum);
	const levels = Float32Array.from(bytes, (b) => LOWEST_DB + STEP_DB * b.charCodeAt(0));
	const dx = r.rateHz / levels.length;
	return { kind: 'frequency', x0: r.centerHz - r.rateHz / 2, dx, levels, t: r.t };
}

/** Returns the frequencies that are heard. */
export function channel(mode: Mode, listenHz: number, bandwidthHz: number): [number, number] {
	if (mode === 'USB') return [listenHz + SIDEBAND_LOW_HZ, listenHz + SIDEBAND_LOW_HZ + bandwidthHz];
	if (mode === 'LSB') return [listenHz - SIDEBAND_LOW_HZ - bandwidthHz, listenHz - SIDEBAND_LOW_HZ];
	return [listenHz - bandwidthHz / 2, listenHz + bandwidthHz / 2];
}

/** What the receiver is used for at the moment. */
export type Use = 'Sound' | 'Digital' | 'Data';

/** Returns the frequencies that are used, or null for all. */
export function inUse(s: ReceiverSettings, use: Use): [number, number] | null {
	if (use === 'Sound') return channel(s.mode, s.listenHz, s.bandwidthHz);
	if (use === 'Data' && s.decode !== 'pagers') return null;
	const width = use === 'Data' ? PAGER_WIDTH_HZ : digitalWidth(s);
	return [s.listenHz - width / 2, s.listenHz + width / 2];
}

/** Returns the steps to tune in. */
export const tuningStep = (s: ReceiverSettings, use: Use) => (use === 'Digital' ? 100 : use === 'Data' ? 2500 : MODES[s.mode].stepHz);

export const roundTo = (hz: number, step: number) => Math.round(hz / step) * step;

/** Joins 16-bit samples, low byte first, that arrive in pieces of any length. */
export class SampleReader {
	#left: number | null = null;

	read(bytes: Uint8Array): Float32Array<ArrayBuffer> {
		let all = bytes;
		if (this.#left !== null) {
			all = new Uint8Array(bytes.length + 1);
			all[0] = this.#left;
			all.set(bytes, 1);
		}
		this.#left = all.length % 2 ? all[all.length - 1] : null;
		const view = new DataView(all.buffer, all.byteOffset, all.length);
		return Float32Array.from({ length: all.length >> 1 }, (_, i) => view.getInt16(2 * i, true) / 32768);
	}
}
