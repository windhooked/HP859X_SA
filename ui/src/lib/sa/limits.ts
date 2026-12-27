import { xAt, type Spectrum } from './spectrum';
import { formatHz, parseDB, parseHz } from './units';

export interface LimitPoint {
	hz: number;
	dBm: number;
}

/** A line of levels that the spectrum must stay below (upper) or above (lower). */
export interface LimitLine {
	kind: 'upper' | 'lower';
	/** in order of frequency */
	points: LimitPoint[];
}

/** Returns the limit at a frequency, or NaN outside the line. */
export function limitAt(line: LimitLine, hz: number): number {
	const p = line.points;
	if (p.length === 0 || hz < p[0].hz || hz > p[p.length - 1].hz) return NaN;
	// At a step (two points at one frequency) the stricter limit counts.
	let limit = NaN;
	for (let i = 0; i < p.length; i++) {
		let at = NaN;
		if (p[i].hz === hz) at = p[i].dBm;
		else if (i > 0 && p[i - 1].hz < hz && hz < p[i].hz) {
			at = p[i - 1].dBm + ((hz - p[i - 1].hz) / (p[i].hz - p[i - 1].hz)) * (p[i].dBm - p[i - 1].dBm);
		}
		if (Number.isNaN(at)) continue;
		if (Number.isNaN(limit)) limit = at;
		else limit = line.kind === 'upper' ? Math.min(limit, at) : Math.max(limit, at);
	}
	return limit;
}

export interface LimitResult {
	/** how many points were under or over a line's frequencies */
	tested: number;
	pass: boolean;
	/** the least distance to a limit; negative beyond it */
	marginDB: number;
	/** where the margin is least */
	worst: number;
	/** first and last point of each stretch beyond a limit */
	failures: [number, number][];
}

export function checkLimits(s: Spectrum, lines: LimitLine[]): LimitResult {
	const r: LimitResult = { tested: 0, pass: true, marginDB: Infinity, worst: -1, failures: [] };
	if (s.kind !== 'frequency') return r;
	for (let i = 0; i < s.levels.length; i++) {
		if (Number.isNaN(s.levels[i])) continue; // not measured yet
		let margin = Infinity;
		for (const line of lines) {
			const limit = limitAt(line, xAt(s, i));
			if (Number.isNaN(limit)) continue;
			margin = Math.min(margin, line.kind === 'upper' ? limit - s.levels[i] : s.levels[i] - limit);
		}
		if (margin === Infinity) continue;
		r.tested++;
		if (margin < r.marginDB) [r.marginDB, r.worst] = [margin, i];
		if (margin >= 0) continue;
		r.pass = false;
		const last = r.failures[r.failures.length - 1];
		if (last && last[1] === i - 1) last[1] = i;
		else r.failures.push([i, i]);
	}
	return r;
}

/** Reads lines like "88 MHz, -40". Throws an Error that names the wrong line. */
export function parseLimitPoints(text: string): LimitPoint[] {
	const points = text.split('\n').flatMap((line, i) => {
		if (line.trim() === '') return [];
		const [f, l, ...rest] = line.split(/[,;\t]/);
		const hz = parseHz(f ?? '');
		const dBm = parseDB(l ?? '');
		if (hz === null || dBm === null || rest.length > 0) {
			throw new Error(`Line ${i + 1}: write a frequency and a level, like "88 MHz, -40"`);
		}
		return [{ hz, dBm }];
	});
	if (points.length === 1) throw new Error('A limit needs at least two points');
	return points.sort((a, b) => a.hz - b.hz);
}

export const formatLimitPoints = (points: LimitPoint[]) =>
	points.map((p) => `${formatHz(p.hz)}, ${Number(p.dBm.toFixed(2))}`).join('\n');

/**
 * Makes an upper limit that follows a spectrum from marginDB above it: each of
 * segments parts of the range gets a flat limit over its highest level.
 */
export function limitFrom(s: Spectrum, marginDB: number, segments = 20): LimitPoint[] {
	const points: LimitPoint[] = [];
	const last = s.levels.length - 1;
	const n = Math.min(segments, last);
	for (let k = 0; k < n; k++) {
		const from = Math.round((k * last) / n);
		const to = Math.round(((k + 1) * last) / n);
		let top = -Infinity;
		for (let i = from; i <= to; i++) top = Math.max(top, s.levels[i]);
		const dBm = Math.round((top + marginDB) * 10) / 10;
		points.push({ hz: Math.round(xAt(s, from)), dBm }, { hz: Math.round(xAt(s, to)), dBm });
	}
	return points;
}
