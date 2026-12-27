import { highest } from './peaks';
import { indexAt, lastX, toDBm, toMilliwatts, xAt, type Spectrum } from './spectrum';

/**
 * The analyzer's filters pass as much noise as an ideal filter this much wider
 * than their 3 dB bandwidth.
 */
const NOISE_BANDWIDTH = 1.128;

/** Returns the power between two frequencies in dBm, or NaN with no points there. */
export function channelPower(s: Spectrum, fromHz: number, toHz: number): number {
	if (s.kind !== 'frequency' || fromHz < s.x0 - s.dx / 2 || toHz > lastX(s) + s.dx / 2) return NaN;
	let sum = 0;
	let n = 0;
	for (let i = indexAt(s, fromHz); i <= indexAt(s, toHz); i++) {
		if (xAt(s, i) < fromHz || xAt(s, i) > toHz) continue;
		sum += toMilliwatts(s.levels[i]);
		n++;
	}
	if (n === 0) return NaN;
	return toDBm(((sum / n) * (toHz - fromHz)) / (s.settings.rbwHz * NOISE_BANDWIDTH));
}

/** Returns the level of noise in a bandwidth of 1 Hz. */
export const noiseDensity = (dBm: number, rbwHz: number) =>
	dBm - 10 * Math.log10(rbwHz * NOISE_BANDWIDTH);

export interface Band {
	fromHz: number;
	toHz: number;
}

/** Returns the band that holds a part of all the power, with equal rests outside. */
export function occupiedBand(s: Spectrum, part: number): Band | null {
	if (s.kind !== 'frequency') return null;
	const sums = new Float64Array(s.levels.length + 1);
	for (let i = 0; i < s.levels.length; i++) sums[i + 1] = sums[i] + toMilliwatts(s.levels[i]);
	const total = sums[s.levels.length];
	const where = (power: number) => {
		let i = 0;
		while (i < s.levels.length - 1 && sums[i + 1] < power) i++;
		// Each point stands for the half step on both sides of it.
		return xAt(s, i - 0.5 + (power - sums[i]) / (sums[i + 1] - sums[i]));
	};
	const rest = (total * (1 - part)) / 2;
	return { fromHz: where(rest), toHz: where(total - rest) };
}

/** Returns the band around point peak where the level is within down dB of it. */
export function bandwidthAt(s: Spectrum, peak: number, down: number): Band | null {
	const l = s.levels;
	const level = l[peak] - down;
	const edge = (step: 1 | -1) => {
		let i = peak;
		while (l[i] > level) {
			i += step;
			if (i < 0 || i >= l.length) return null;
		}
		return xAt(s, i - (step * (level - l[i])) / (l[i - step] - l[i]));
	};
	const fromHz = edge(-1);
	const toHz = edge(1);
	return fromHz === null || toHz === null ? null : { fromHz, toHz };
}

export interface Harmonic {
	number: number;
	hz: number;
	/** null outside the measured range */
	dBm: number | null;
}

/** Returns the levels near the multiples of a frequency, the first being itself. */
export function harmonics(s: Spectrum, fundamentalHz: number, count: number): Harmonic[] {
	return Array.from({ length: count }, (_, k) => {
		const number = k + 1;
		const hz = number * fundamentalHz;
		if (hz > lastX(s) || hz < s.x0) return { number, hz, dBm: null };
		// The fundamental is known to one point, so its multiples are less certain.
		const slack = number * s.dx + s.settings.rbwHz / 2;
		const from = indexAt(s, hz - slack);
		const near = Array.prototype.slice.call(s.levels, from, indexAt(s, hz + slack) + 1);
		const at = from + highest(near);
		return { number, hz: number === 1 ? hz : xAt(s, at), dBm: s.levels[at] };
	});
}

/** Returns the total harmonic distortion in percent, or null if none is in range. */
export function distortion(list: Harmonic[]): number | null {
	const [first, ...rest] = list;
	const seen = rest.filter((h) => h.dBm !== null);
	if (first?.dBm == null || seen.length === 0) return null;
	const sum = seen.reduce((mW, h) => mW + toMilliwatts(h.dBm as number), 0);
	return 100 * Math.sqrt(sum / toMilliwatts(first.dBm));
}
