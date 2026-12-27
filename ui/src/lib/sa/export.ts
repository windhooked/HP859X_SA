import { xAt, type Spectrum } from './spectrum';

/** Returns traces as CSV, one row for each point. All traces share s's axis. */
export function toCSV(s: Spectrum, traces: Record<string, ArrayLike<number>>): string {
	const names = Object.keys(traces);
	const x = s.kind === 'time' ? 'time_s' : 'frequency_hz';
	const rows = [[x, ...names.map((n) => `${n}_dbm`)].join(',')];
	const digits = s.kind === 'time' ? 9 : 1;
	for (let i = 0; i < s.levels.length; i++) {
		const levels = names.map((n) => (Number.isFinite(traces[n][i]) ? traces[n][i].toFixed(2) : ''));
		rows.push([xAt(s, i).toFixed(digits), ...levels].join(','));
	}
	return rows.join('\n') + '\n';
}

/** Returns a file name for something measured at a time, e.g. spectrum_2026-12-27_093015. */
export function fileName(what: string, t: number, suffix: string): string {
	const d = new Date(t);
	const two = (n: number) => String(n).padStart(2, '0');
	const day = `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;
	return `${what}_${day}_${two(d.getHours())}${two(d.getMinutes())}${two(d.getSeconds())}.${suffix}`;
}
