import type { Mode, ReceiverChange, ReceiverSettings, Transmitter } from './types';

/** What the receiver can be tuned to; see pkg/saweb. */
const REACH = { if: [9e3, 26.5e9], antenna: [500e3, 1766e6] } as const;

export const reaches = (path: string, hz: number) => {
	const [lo, hi] = path === 'if' ? REACH.if : REACH.antenna;
	return hz >= lo && hz <= hi;
};

// As SatNOGS DB calls them. The others are data, which need no sound.
const SOUNDS: Record<string, Mode> = { FM: 'NFM', FMN: 'NFM', SSTV: 'NFM', AFSK: 'NFM', AM: 'AM', USB: 'USB', LSB: 'LSB', CW: 'USB' };
/** the pitch at which Morse code is heard */
const CW_PITCH_HZ = 700;

/** Returns what to change to follow a satellite and receive one of its signals. */
export function follow(number: number, t: Transmitter): ReceiverChange {
	const hz = Math.round(t.hz - (t.mode === 'CW' ? CW_PITCH_HZ : 0));
	const mode = SOUNDS[t.mode];
	return { track: number, centerHz: hz, listenHz: hz, ...(mode && { mode }) };
}

/** Reports whether the receiver is tuned to a signal of the satellite it follows. */
export const receives = (r: ReceiverSettings, number: number, t: Transmitter) =>
	r.track === number && follow(number, t).listenHz === r.listenHz && (SOUNDS[t.mode] ?? r.mode) === r.mode;

/** Reads "-22.5", "22.5 S" or "22° 30' S". */
export function parseDegrees(text: string, directions: 'NS' | 'EW'): number | null {
	const m = /^\s*([+\-−]?)\s*(\d+(?:\.\d+)?)\s*°?\s*(?:(\d+(?:\.\d+)?)\s*['′]\s*)?(?:(\d+(?:\.\d+)?)\s*["″]\s*)?([NSEW]?)\s*$/i.exec(text.replace(',', '.'));
	if (!m) return null;
	const [minutes, seconds, letter] = [Number(m[3] ?? 0), Number(m[4] ?? 0), m[5].toUpperCase()];
	if (minutes >= 60 || seconds >= 60 || (letter && (m[1] || !directions.includes(letter)))) return null;
	const v = Number(m[2]) + minutes / 60 + seconds / 3600;
	if (v > (directions === 'NS' ? 90 : 180)) return null;
	return (m[1] && m[1] !== '+') || (letter && letter === directions[1]) ? -v : v;
}

export const formatDegrees = (v: number, directions: 'NS' | 'EW') =>
	`${Number(Math.abs(v).toFixed(4))}°${v === 0 ? '' : ` ${directions[v < 0 ? 1 : 0]}`}`;

const COMPASS = ['N', 'NE', 'E', 'SE', 'S', 'SW', 'W', 'NW'];
export const compass = (azimuth: number) => COMPASS[Math.round(azimuth / 45) % 8];

/** Formats a time span to the second, or to the minute if it is long. */
export function formatSpan(ms: number): string {
	const s = Math.max(0, Math.round(ms / 1000));
	if (s < 60) return `${s} s`;
	if (s < 3600) return `${Math.floor(s / 60)} min ${s % 60} s`;
	return `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min`;
}

/** Formats how old something is. */
export function formatAge(ms: number): string {
	const h = ms / 3_600_000;
	return h < 1 ? 'less than an hour' : h < 48 ? `${Math.floor(h)} h` : `${Math.floor(h / 24)} days`;
}

/** Returns a place in the sky on a circle of radius 1 around straight up; north is at the top. */
export function onSky(azimuth: number, elevation: number): [number, number] {
	const r = (90 - Math.max(elevation, 0)) / 90;
	const a = (azimuth * Math.PI) / 180;
	return [r * Math.sin(a), -r * Math.cos(a)];
}
