import { describe, expect, test } from 'bun:test';
import { DEFAULT_BANDS, formatBands, parseBands } from './bands';
import { decodedCSV, readings, stations } from './decoded';
import { average, formatRate, idealLevels, MODULATIONS, parseRate } from './digital';
import { toCSV } from './export';
import { parseFormula } from './formula';
import { Hold } from './hold';
import { checkLimits, formatLimitPoints, limitAt, limitFrom, parseLimitPoints } from './limits';
import { bandwidthAt, channelPower, distortion, harmonics, noiseDensity, occupiedBand } from './measure';
import { findPeaks } from './peaks';
import { channel, fromReception, inUse, roundTo, SampleReader } from './reception';
import { readRecording } from './recording';
import { compass, follow, formatAge, formatDegrees, formatSpan, onSky, parseDegrees, reaches, receives } from './satellites';
import { fromTrace, resample, toDBm, toMilliwatts, type Spectrum } from './spectrum';
import type { Decoded, Settings } from './types';
import { formatHz, formatLevel, formatSeconds, parseHz, parseSeconds, step125, step13, ticks } from './units';

const settings = (startHz: number, stopHz: number, rbwHz = 1e6): Settings => ({
	centerHz: (startHz + stopHz) / 2, spanHz: stopHz - startHz, startHz, stopHz,
	refLevel: 0, dbPerDiv: 10, attenDb: 10, rbwHz, vbwHz: rbwHz, sweepS: 0.02, detector: 'SMP'
});

/** Tones through a Gaussian filter, over a noise floor. */
function tones(startHz: number, stopHz: number, rbwHz: number, list: [number, number][], floor = -90, n = 401): Spectrum {
	const levels = Array.from({ length: n }, (_, i) => {
		const f = startHz + (i * (stopHz - startHz)) / (n - 1);
		return toDBm(list.reduce(
			(mW, [hz, dBm]) => mW + toMilliwatts(dBm - 3.0103 * ((f - hz) / (rbwHz / 2)) ** 2),
			toMilliwatts(floor)
		));
	});
	return fromTrace({ seq: 1, t: 0, settings: settings(startHz, stopHz, rbwHz), levels });
}
const flat = (levels: number[], startHz = 0, stopHz = levels.length - 1) =>
	fromTrace({ seq: 1, t: 0, settings: settings(startHz, stopHz), levels });

describe('units', () => {
	test('frequencies', () => {
		expect(formatHz(300e6)).toBe('300 MHz');
		expect(formatHz(1234567890)).toBe('1.23456789 GHz');
		expect(formatHz(1234567890, 1e5)).toBe('1.2346 GHz');
		expect(formatHz(0)).toBe('0 Hz');
		expect([parseHz('300'), parseHz('1.5G'), parseHz('88 mhz'), parseHz('9k'), parseHz('5 Hz')])
			.toEqual([300e6, 1.5e9, 88e6, 9e3, 5]);
		expect([parseHz(''), parseHz('12 parsecs'), parseHz('1;CAL INIT')]).toEqual([null, null, null]);
	});
	test('times and levels', () => {
		expect([formatSeconds(0.02), formatSeconds(1.5), formatSeconds(25e-6), formatSeconds(100), formatSeconds(0)])
			.toEqual(['20 ms', '1.5 s', '25 µs', '100 s', '0 s']);
		expect(parseSeconds('1.5s')).toBe(1.5);
		expect(parseSeconds('20')).toBeCloseTo(0.02);
		expect(formatLevel(-20.016)).toBe('−20.02 dBm');
		expect(formatLevel(-200)).toBe('—');
	});
	test('steps', () => {
		expect([step13(1e3, true), step13(3e3, true), step13(1e6, false), step13(3e6, false)]).toEqual([3e3, 1e4, 3e5, 1e6]);
		expect([step125(0.02, true), step125(0.02, false), step125(1, false), step125(6, true)]).toEqual([0.05, 0.01, 0.5, 10]);
		expect(ticks(0, 100, 5).at).toEqual([0, 20, 40, 60, 80, 100]);
		expect(ticks(5, 5, 5).at).toEqual([]);
	});
});

test('zero span is over time', () => {
	const s = fromTrace({ seq: 1, t: 0, settings: settings(5e6, 5e6), levels: [1, 2, 3] });
	expect([s.kind, s.x0, s.dx]).toEqual(['time', 0, 0.01]);
});

test('resample', () => {
	const s = flat([0, 10, 20], 100, 300);
	expect(Array.from(resample(s, flat([0, 0, 0, 0, 0], 50, 350)))).toEqual([NaN, 2.5, 10, 17.5, NaN]);
});

describe('peaks', () => {
	const s = flat([-90, -20, -90, -84, -90, -40, -50, -41, -90, -30, -30, -30, -90]);
	test('by height, with excursion and threshold', () => {
		expect(findPeaks(s, -80, 6)).toEqual([1, 10, 5, 7]);
		expect(findPeaks(s, -80, 10.5)).toEqual([1, 10, 5]);
		expect(findPeaks(s, -35, 6)).toEqual([1, 10]);
		expect(findPeaks(s, -99, 6, 2)).toHaveLength(2);
	});
	test('a slope at the edge is not a peak', () => expect(findPeaks(flat([0, -30, -60, -30, 0]), -99, 6)).toEqual([]));
});

describe('limits', () => {
	const upper = { kind: 'upper' as const, points: parseLimitPoints('2 Hz, -50\n\n4 Hz, -30\n4 Hz,-60\n6 Hz,-60') };
	test('between points and at a step', () => {
		expect([1, 2, 3, 4, 5, 7].map((f) => limitAt(upper, f))).toEqual([NaN, -50, -40, -60, -60, NaN]);
	});
	test('check', () => {
		const r = checkLimits(flat([0, 0, -55, -55, -55, -55, -70, 0]), [upper]);
		expect(r).toEqual({ tested: 5, pass: false, marginDB: -5, worst: 4, failures: [[4, 5]] });
		const lower = { kind: 'lower' as const, points: upper.points };
		expect(checkLimits(flat([-99, -99, -45, -39, -29, -59, -59, -99]), [lower]).pass).toBe(true);
		expect(checkLimits(flat([1, 1]), [upper]).tested).toBe(0);
	});
	test('text', () => {
		expect(parseLimitPoints(formatLimitPoints(upper.points))).toEqual(upper.points);
		expect(() => parseLimitPoints('88 MHz, -40\nhello')).toThrow('Line 2');
		expect(() => parseLimitPoints('88 MHz, -40')).toThrow('two points');
	});
	test('from a trace, which then passes', () => {
		const s = tones(88e6, 108e6, 1e5, [[94e6, -30], [101e6, -50]]);
		const r = checkLimits(s, [{ kind: 'upper', points: limitFrom(s, 3) }]);
		expect(r.tested).toBe(401);
		expect(r.pass).toBe(true);
		expect(r.marginDB).toBeCloseTo(3, 0);
	});
});

describe('measurements', () => {
	test('channel power of a tone is its level', () => {
		const s = tones(99e6, 101e6, 3e4, [[100e6, -20]], -150);
		// A Gaussian filter's noise bandwidth is 1.064 of its 3 dB width, not 1.128.
		expect(channelPower(s, 99.5e6, 100.5e6)).toBeCloseTo(-20 + 10 * Math.log10(1.0645 / 1.128), 1);
		expect(channelPower(s, 98e6, 100e6)).toBeNaN();
	});
	test('channel power of noise follows the width', () => {
		const s = flat(new Array(401).fill(-80), 0, 400e6); // 1 MHz filter
		expect(channelPower(s, 100e6, 200e6)).toBeCloseTo(-80 + 20 - 10 * Math.log10(1.128), 1);
		expect(noiseDensity(-80, 1e6)).toBeCloseTo(-140.5, 1);
	});
	test('occupied bandwidth', () => {
		const levels = Array.from({ length: 401 }, (_, i) => (i >= 100 && i < 300 ? -20 : -120));
		const b = occupiedBand(flat(levels, 0, 400), 0.99)!;
		expect(b.toHz - b.fromHz).toBeCloseTo(198, 1);
		expect((b.toHz + b.fromHz) / 2).toBeCloseTo(199.5, 1);
	});
	test('bandwidth at a level', () => {
		const s = tones(99e6, 101e6, 3e5, [[100e6, -20]], -150);
		const b = bandwidthAt(s, 200, 3.0103)!;
		expect((b.toHz - b.fromHz) / 3e5).toBeCloseTo(1, 2);
		expect(bandwidthAt(tones(100e6, 101e6, 3e5, [[100e6, -20]]), 0, 3)).toBeNull();
	});
	test('harmonics', () => {
		const s = tones(0, 1e9, 3e6, [[151e6, -10], [302e6, -40], [453e6, -50]], -100, 1001);
		const h = harmonics(s, 151e6, 7);
		expect(h.map((x) => (x.dBm === null ? null : Math.round(x.dBm)))).toEqual([-10, -40, -50, -100, -100, -100, null]);
		expect(distortion(h)).toBeCloseTo(100 * Math.sqrt(1e-3 + 1e-4), 1);
		expect(distortion(harmonics(s, 900e6, 3))).toBeNull();
	});
});

describe('formulas', () => {
	const traces = { A: [-10, -20], R: [-13, -30], avg: undefined };
	const run = (f: string) => {
		const v = parseFormula(f, Object.keys(traces))(traces);
		return typeof v === 'number' ? v : Array.from(v);
	};
	test('work', () => {
		expect(run('A - R')).toEqual([3, 10]);
		expect(run('a-r+3')).toEqual([6, 13]);
		expect(run('2 * (A + 10) - -1')).toEqual([1, -19]);
		expect(run('10 - 4 - 3')).toBe(3);
		expect(run('smooth(A, 3)')).toEqual([-15, -15]);
		expect((run('psum(A, A)') as number[])[0]).toBeCloseTo(-6.99, 2);
		expect(run('max(A, -15)')).toEqual([-10, -15]);
	});
	test('explain mistakes', () => {
		for (const [f, why] of [
			['', 'ends too early'], ['A -', 'ends too early'], ['A R', 'Did not expect "R"'], ['(A', 'ends too early'],
			['B', 'Unknown name "B"'], ['alert(1)', 'Unknown name "alert"'], ['constructor(1)', 'Unknown'], ['avg', 'no trace avg'], ['smooth(A, 0)', 'smooth()']
		]) expect(() => run(f)).toThrow(why);
	});
});

test('hold', () => {
	const h = new Hold();
	h.add(flat([-10, -30]), 10);
	h.add(flat([-20, -20]), 10);
	expect([Array.from(h.max), Array.from(h.min), h.sweeps]).toEqual([[-10, -20], [-20, -30], 2]);
	expect(h.average[0]).toBeCloseTo(toDBm((0.1 + 0.01) / 2), 6);
	h.add(flat([-50, -50], 5, 6), 10); // another axis starts again
	expect([h.sweeps, h.max[0]]).toEqual([1, -50]);
});

test('band labels', () => {
	expect(parseBands(formatBands(DEFAULT_BANDS))).toEqual(DEFAULT_BANDS);
	expect(() => parseBands('108 MHz, 88 MHz, FM')).toThrow('Line 1');
});

test('recording', async () => {
	const set = settings(0, 2);
	const text = [
		{ format: 'hp859x-recording-1', started: '2026', identity: {} }, { settings: set }, { t: 1, levels: [1, 2, 3] },
		{ settings: { ...set, startHz: 1 } }, { t: 2, levels: [4, 5, 6] }
	].map((v) => JSON.stringify(v)).join('\n') + '\n{"t":3,"lev';
	async function* pieces() {
		for (let i = 0; i < text.length; i += 7) yield text.slice(i, i + 7);
	}
	const r = await readRecording('x', pieces());
	expect(r.sweeps.map((s) => [s.t, s.x0, Array.from(s.levels)])).toEqual([[1, 0, [1, 2, 3]], [2, 1, [4, 5, 6]]]);
	async function* wrong() { yield '{"a":1}\n'; }
	expect(readRecording('x', wrong())).rejects.toThrow('not a recording');
});

test('CSV', () => {
	expect(toCSV(flat([-1, -2]), { live: [-1, -2], max: [NaN, 0] }))
		.toBe('frequency_hz,live_dbm,max_dbm\n0.0,-1.00,\n1.0,-2.00,0.00\n');
});

describe('receiver', () => {
	test('spectrum', () => {
		const s = fromReception({ t: 5, centerHz: 100e6, rateHz: 4000, spectrum: btoa('\x00\x0a\xff\x01'), levelDb: 0, open: true, overload: false });
		expect(Array.from(s.levels)).toEqual([-127.5, -122.5, 0, -127]);
		expect([s.x0, s.dx, s.t]).toEqual([99998000, 1000, 5]);
	});
	test('channel', () => {
		expect(channel('AM', 1000, 200)).toEqual([900, 1100]);
		expect(channel('USB', 1000, 300)).toEqual([1200, 1500]);
		expect(channel('LSB', 1000, 300)).toEqual([500, 800]);
		expect(roundTo(94_123_456, 50e3)).toBe(94_100_000);
	});
	test('sound in pieces', () => {
		const r = new SampleReader();
		const got = [[0x00], [0x40, 0x00], [0xc0], [], [0xff, 0x7f, 1]].flatMap((b) => Array.from(r.read(Uint8Array.from(b))));
		expect(got).toEqual([0.5, -0.5, 32767 / 32768]);
	});
});

describe('digital', () => {
	test('ideal symbols have an average power of 1', () => {
		for (const { points } of Object.values(MODULATIONS)) {
			if (points) expect(points.reduce((sum, [i, q]) => sum + i * i + q * q, 0) / points.length).toBeCloseTo(1);
		}
		expect(MODULATIONS['64QAM'].points).toHaveLength(64);
		expect(idealLevels('QPSK')).toEqual([-0.7071, 0.7071]);
		expect(idealLevels('16QAM')).toHaveLength(4);
		expect(idealLevels('BPSK')).toEqual([-1, 0, 1]);
		expect(idealLevels('4FSK')).toHaveLength(4);
	});
	test('symbol rates', () => {
		expect(['9600', '72k', '1.5 ksym/s', '4800 baud', '2 M', 'x', '-5', ''].map(parseRate)).toEqual([9600, 72e3, 1500, 4800, 2e6, null, null, null]);
		expect(formatRate(38400.004)).toBe('38400 sym/s');
	});
	test('average', () => {
		const one = { t: 0, listenHz: 1, modulation: 'QPSK' as const, locked: true, errorPct: 3, peakPct: 5, offsetHz: 10, symbolRate: 100, symbols: 1, eye: [] };
		const got = average([one, { ...one, locked: false, errorPct: 90 }, { ...one, errorPct: 4, peakPct: 9, offsetHz: 20 }])!;
		expect([got.errorPct, got.peakPct, got.offsetHz]).toEqual([Math.sqrt(12.5), 9, 15]);
		expect(average([one, { ...one, locked: false }])).toBeNull();
		expect(average([])).toBeNull();
	});
});

describe('decoded messages', () => {
	const message = (t: number, source: string, data = {}, kind: Decoded['kind'] = 'sensors'): Decoded => ({ t, kind, source, data });
	test('stations', () => {
		const got = stations([message(1, 'a'), message(2, 'b'), message(3, 'p', {}, 'pagers'), message(4, 'a', { x: 1 })], 'sensors');
		expect(got.map((s) => [s.source, s.t, s.count, s.data])).toEqual([['a', 4, 2, { x: 1 }], ['b', 2, 1, {}]]);
	});
	test('readings', () => {
		expect(readings({ model: 'X', id: 3, temperature_C: -1.25, humidity: 55, wind_avg_km_h: 10, battery_ok: 0, rssi: -1, flags: [1], state: 'open' }))
			.toBe('temperature −1.25 °C, humidity 55 %, wind avg 10 km/h, state open, battery low');
	});
	test('CSV', () => {
		expect(decodedCSV([message(0, '=1+1', { n: -5, text: 'a "b", c' }), message(1000, 's', { other: [1, 2] })]))
			.toBe(`time,kind,source,n,text,other\n1970-01-01T00:00:00.000Z,sensors,'=1+1,-5,"a ""b"", c",\n1970-01-01T00:00:01.000Z,sensors,s,,,"[1,2]"\n`);
	});
	test('channel in use', () => {
		const set = { mode: 'AM', listenHz: 1e6, bandwidthHz: 8e3, modulation: 'QPSK', symbolRate: 1e4, rollOff: 0.5, decode: 'pagers' } as never;
		expect(inUse(set, 'Sound')).toEqual([996e3, 1004e3]);
		expect(inUse(set, 'Digital')).toEqual([992500, 1007500]);
		expect(inUse(set, 'Data')).toEqual([992e3, 1008e3]);
		expect(inUse({ ...(set as object), decode: 'sensors' } as never, 'Data')).toBeNull();
	});
});

describe('satellites', () => {
	const signal = (hz: number, mode: string) => ({ hz, mode, text: '' });
	test('following', () => {
		expect(follow(5, signal(145.8e6, 'FM'))).toEqual({ track: 5, centerHz: 145.8e6, listenHz: 145.8e6, mode: 'NFM' });
		expect(follow(5, signal(435.605e6, 'CW'))).toEqual({ track: 5, centerHz: 435604300, listenHz: 435604300, mode: 'USB' });
		expect(follow(5, signal(137.9e6, 'LRPT'))).toEqual({ track: 5, centerHz: 137.9e6, listenHz: 137.9e6 });
		const r = { track: 5, listenHz: 435604300, mode: 'USB' } as never;
		expect([receives(r, 5, signal(435.605e6, 'CW')), receives(r, 6, signal(435.605e6, 'CW')), receives(r, 5, signal(435.605e6, 'FM'))]).toEqual([true, false, false]);
		expect([reaches('antenna', 2.4e9), reaches('if', 2.4e9), reaches('antenna', 137e6)]).toEqual([false, true, true]);
	});
	test('positions', () => {
		expect(['-22.5', '22.5 S', "22° 30' S", '48,1', '48.1N', `10°30'36"N`].map((t) => parseDegrees(t, 'NS'))).toEqual([-22.5, -22.5, -22.5, 48.1, 48.1, 10.51]);
		expect(['91', '10 E', '-10 S', "10 70'", 'north', ''].map((t) => parseDegrees(t, 'NS'))).toEqual([null, null, null, null, null, null]);
		expect([parseDegrees('170 W', 'EW'), parseDegrees('−74', 'EW')]).toEqual([-170, -74]);
		expect([formatDegrees(-22.5, 'NS'), formatDegrees(17.08333, 'EW'), formatDegrees(0, 'NS')]).toEqual(['22.5° S', '17.0833° E', '0°']);
	});
	test('sky and times', () => {
		expect([0, 44, 180, 359].map(compass)).toEqual(['N', 'NE', 'S', 'N']);
		const near = (got: number[], want: number[]) => got.forEach((v, i) => expect(v).toBeCloseTo(want[i]));
		near(onSky(0, 0), [0, -1]);
		near(onSky(90, 45), [0.5, 0]);
		near(onSky(123, 90), [0, 0]);
		expect([formatSpan(-5), formatSpan(59_400), formatSpan(61_000), formatSpan(3_700_000)]).toEqual(['0 s', '59 s', '1 min 1 s', '1 h 1 min']);
		expect([formatAge(10), formatAge(47 * 3.6e6), formatAge(73 * 3.6e6)]).toEqual(['less than an hour', '47 h', '3 days']);
	});
});
