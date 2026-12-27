import type { Scan, Settings, Trace } from './types';

/** Levels at equal steps of frequency, or of time in zero span. */
export interface Points {
	kind: 'frequency' | 'time';
	/** of the first point: Hz or seconds */
	x0: number;
	dx: number;
	levels: ArrayLike<number>;
	/** milliseconds since 1970 */
	t: number;
}

/** What the analyzer measured, in dBm. */
export interface Spectrum extends Points {
	settings: Settings;
}

export function fromTrace(trace: Trace): Spectrum {
	const { settings, levels, t } = trace;
	const steps = levels.length - 1;
	if (settings.stopHz <= settings.startHz) {
		return { kind: 'time', x0: 0, dx: settings.sweepS / steps, levels, settings, t };
	}
	const dx = (settings.stopHz - settings.startHz) / steps;
	return { kind: 'frequency', x0: settings.startHz, dx, levels, settings, t };
}

export function fromScan(scan: Scan): Spectrum {
	const { startHz, stepHz, levels, settings, t } = scan;
	return { kind: 'frequency', x0: startHz, dx: stepHz, levels, settings, t };
}

export const lastX = (s: Points) => s.x0 + (s.levels.length - 1) * s.dx;

export const xAt = (s: Points, i: number) => s.x0 + i * s.dx;

/** Returns the point nearest x, held to the ends. */
export function indexAt(s: Points, x: number): number {
	return Math.min(Math.max(Math.round((x - s.x0) / s.dx), 0), s.levels.length - 1);
}

export function sameAxis(a: Spectrum, b: Spectrum): boolean {
	return (
		a.kind === b.kind && a.levels.length === b.levels.length && a.x0 === b.x0 && a.dx === b.dx
	);
}

/** Returns levels at the points of onto, and NaN where s has none. */
export function resample(s: Spectrum, onto: Spectrum): ArrayLike<number> {
	if (sameAxis(s, onto)) return s.levels;
	const out = new Float64Array(onto.levels.length).fill(NaN);
	if (s.kind !== onto.kind) return out;
	const last = s.levels.length - 1;
	for (let i = 0; i < out.length; i++) {
		const at = (xAt(onto, i) - s.x0) / s.dx;
		// Rounding must not lose the end points.
		if (at < -1e-6 || at > last + 1e-6) continue;
		const k = Math.min(Math.max(Math.floor(at), 0), last - 1);
		out[i] = s.levels[k] + (at - k) * (s.levels[k + 1] - s.levels[k]);
	}
	return out;
}

export const toMilliwatts = (dBm: number) => 10 ** (dBm / 10);
export const toDBm = (mW: number) => 10 * Math.log10(mW);
