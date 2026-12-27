import type { DigitalResult, Modulation, ReceiverSettings } from './types';

const ring = (n: number, first = 0) =>
	Array.from({ length: n }, (_, i): [number, number] => {
		const at = first + (2 * Math.PI * i) / n;
		return [Math.cos(at), Math.sin(at)];
	});
const steps = (n: number) => Array.from({ length: n }, (_, i) => 2 * i - n + 1);
const grid = (side: number) => {
	const scale = Math.sqrt((3 / 2) / (side * side - 1));
	return steps(side).flatMap((i) => steps(side).map((q): [number, number] => [i * scale, q * scale]));
};

/** The ideal symbols of each modulation: points, or the levels in between. See pkg/sdr. */
export const MODULATIONS: Record<Modulation, { name: string; points?: [number, number][]; levels?: number[] }> = {
	BPSK: { name: 'BPSK', points: ring(2) },
	QPSK: { name: 'QPSK', points: ring(4, Math.PI / 4) },
	PI4: { name: 'π/4-DQPSK', points: ring(4, Math.PI / 4) },
	'8PSK': { name: '8PSK', points: ring(8) },
	'16QAM': { name: '16QAM', points: grid(4) },
	'64QAM': { name: '64QAM', points: grid(8) },
	'2FSK': { name: '2FSK', levels: [-1, 1] },
	'4FSK': { name: '4FSK', levels: [-1, -1 / 3, 1 / 3, 1] },
	OOK: { name: 'On-off keying (OOK)', levels: [-1, 1] }
};

/** Returns the values that I and Q, or the level, should have at the symbols. */
export function idealLevels(m: Modulation): number[] {
	const { points, levels } = MODULATIONS[m];
	if (levels) return levels;
	return [...new Set(points!.flatMap((p) => p).map((v) => Number(v.toFixed(4)) + 0))].sort((a, b) => a - b);
}

/** Returns the width of the measured channel. */
export const digitalWidth = (s: ReceiverSettings) =>
	MODULATIONS[s.modulation].points ? s.symbolRate * (1 + s.rollOff) : s.widthHz;

export const formatRate = (v: number) => `${Number(v.toFixed(2))} sym/s`;

export function parseRate(text: string): number | null {
	const m = /^(\d+\.?\d*|\.\d+)\s*([km]?)\s*(sym\/s|bd|baud|\/s)?$/i.exec(text.trim());
	if (!m) return null;
	return Number(m[1]) * { '': 1, k: 1e3, m: 1e6 }[m[2].toLowerCase() as '' | 'k' | 'm'];
}

/** Averages the numbers of measurements that follow each other; the newest is last. */
export function average(list: DigitalResult[]) {
	const good = list.filter((d) => d.locked);
	const mean = (f: (d: DigitalResult) => number) => good.reduce((sum, d) => sum + f(d), 0) / good.length;
	if (!list.at(-1)?.locked) return null;
	const errorPct = Math.sqrt(mean((d) => d.errorPct ** 2));
	return {
		errorPct,
		errorDb: 20 * Math.log10(errorPct / 100),
		peakPct: Math.max(...good.map((d) => d.peakPct)),
		offsetHz: mean((d) => d.offsetHz),
		symbolRate: mean((d) => d.symbolRate),
		deviationHz: mean((d) => d.deviationHz ?? 0),
		depthDb: mean((d) => d.depthDb ?? 0)
	};
}
