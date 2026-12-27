const PREFIXES: [number, string][] = [
	[1e9, 'GHz'],
	[1e6, 'MHz'],
	[1e3, 'kHz'],
	[1, 'Hz']
];

const trim = (s: string) => (s.includes('.') ? s.replace(/\.?0+$/, '') : s);

/** Formats a frequency, exact to resolution Hz. */
export function formatHz(hz: number, resolution = 1): string {
	const [scale, unit] = PREFIXES.find(([k]) => Math.abs(hz) >= k) ?? PREFIXES[3];
	const decimals = Math.max(0, Math.ceil(Math.log10(scale / Math.max(resolution, 1)) - 1e-9));
	return `${trim((hz / scale).toFixed(decimals))} ${unit}`;
}

export function formatSeconds(s: number): string {
	if (s === 0) return '0 s';
	const [scale, unit] = Math.abs(s) >= 1 ? [1, 's'] : Math.abs(s) >= 1e-3 ? [1e3, 'ms'] : [1e6, 'µs'];
	return `${trim((s * scale).toPrecision(4))} ${unit}`;
}

export const formatX = (kind: 'frequency' | 'time', x: number, resolution: number) =>
	kind === 'time' ? formatSeconds(x) : formatHz(x, resolution);

/** Formats a level. No signal at all, on the linear scale, has no level in dBm. */
export const formatLevel = (dBm: number, unit = 'dBm') =>
	Number.isFinite(dBm) && dBm > -199 ? `${dBm.toFixed(2).replace('-', '−')} ${unit}` : '—';

const number = String.raw`\s*([+\-−]?(?:\d+\.?\d*|\.\d+))\s*`;

function parse(text: string, units: Record<string, number>, plain: number): number | null {
	const m = new RegExp(`^${number}([a-zµ]*)\\s*$`, 'i').exec(text.replace(',', '.'));
	if (!m) return null;
	const scale = m[2] === '' ? plain : units[m[2].toLowerCase()];
	return scale === undefined ? null : Number(m[1].replace('−', '-')) * scale;
}

/** Reads "300M", "1.5 GHz" or "300", which is in MHz. */
export const parseHz = (text: string) => {
	const hz = parse(
		text,
		{ hz: 1, k: 1e3, khz: 1e3, m: 1e6, mhz: 1e6, g: 1e9, ghz: 1e9 },
		1e6
	);
	return hz === null ? null : Math.round(hz);
};

/** Reads "20m", "1.5 s" or "20", which is in ms. */
export const parseSeconds = (text: string) =>
	parse(text, { s: 1, m: 1e-3, ms: 1e-3, u: 1e-6, us: 1e-6, µs: 1e-6 }, 1e-3);

export const parseDB = (text: string) => parse(text, { db: 1, dbm: 1, dm: 1 }, 1);

/** Returns the next value of a sequence such as 1, 2, 5, 10 or 1, 3, 10. */
function stepIn(digits: number[], value: number, up: boolean): number {
	const decade = 10 ** Math.floor(Math.log10(value) + 1e-9);
	const m = value / decade;
	const next = up
		? (digits.find((d) => d > m * 1.01) ?? 10)
		: (digits.findLast((d) => d < m * 0.99) ?? digits[digits.length - 1] / 10);
	return Number((next * decade).toPrecision(3));
}
export const step13 = (value: number, up: boolean) => stepIn([1, 3], value, up);
export const step125 = (value: number, up: boolean) => stepIn([1, 2, 5], value, up);

/** Returns round tick positions between lo and hi, about count of them. */
export function ticks(lo: number, hi: number, count: number): { at: number[]; step: number } {
	const raw = (hi - lo) / Math.max(count, 1);
	if (!(raw > 0)) return { at: [], step: 0 };
	const decade = 10 ** Math.floor(Math.log10(raw));
	const step = decade * ([1, 2, 5, 10].find((m) => m * decade >= raw * (1 - 1e-9)) ?? 10);
	const at: number[] = [];
	for (let i = Math.ceil(lo / step - 1e-9) + 0; i * step <= hi + step * 1e-9; i++) at.push(i * step);
	return { at, step };
}
