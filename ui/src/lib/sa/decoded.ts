import type { Decoded, DecodeKind } from './types';

export interface Preset {
	name: string;
	hz: number;
	rateHz: number;
}

/** What can be decoded, and where to look for it. */
export const KINDS: Record<DecodeKind, { name: string; about: string; presets: Preset[] }> = {
	sensors: {
		name: 'Sensors (rtl_433)',
		about: 'Weather stations, thermometers, tyre pressure sensors, remote controls and many other small devices, anywhere in the band on display.',
		presets: [
			{ name: '433.92 MHz', hz: 433.92e6, rateHz: 960e3 },
			{ name: '868.3 MHz', hz: 868.3e6, rateHz: 960e3 },
			{ name: '315 MHz', hz: 315e6, rateHz: 960e3 },
			{ name: '915 MHz', hz: 915e6, rateHz: 960e3 }
		]
	},
	aircraft: {
		name: 'Aircraft (ADS-B)',
		about: 'Aircraft that report their flight number, place, height and speed. Needs the full width of 2.4 MHz.',
		presets: [{ name: '1090 MHz', hz: 1090e6, rateHz: 2.4e6 }]
	},
	pagers: {
		name: 'Pagers (POCSAG)',
		about: 'Pager messages at 512, 1200 and 2400 bit/s, at the frequency listened to.',
		presets: [{ name: '439.9875 MHz', hz: 439.9875e6, rateHz: 960e3 }]
	}
};

type Data = Record<string, unknown>;
export const number = (d: Data, name: string) => (typeof d[name] === 'number' ? (d[name] as number) : undefined);
export const text = (d: Data, name: string) => (typeof d[name] === 'string' ? (d[name] as string).trim() : '');

/** The last message of a transmitter, and how many there were. */
export interface Station extends Decoded {
	count: number;
}

/** Returns the transmitters of a kind, the last one heard first. */
export function stations(list: Decoded[], kind: DecodeKind): Station[] {
	const all = new Map<string, Station>();
	for (const m of list) {
		if (m.kind !== kind) continue;
		const count = (all.get(m.source)?.count ?? 0) + 1;
		all.delete(m.source);
		all.set(m.source, { ...m, count });
	}
	return [...all.values()].reverse();
}

/** What names a sensor, or says how it was received, and not what it measured. */
const NOT_READINGS = new Set(['model', 'subtype', 'id', 'channel', 'mic', 'mod', 'freq', 'freq1', 'freq2', 'rssi', 'snr', 'noise', 'battery_ok']);
const UNITS: [string, string][] = [
	['_C', '°C'], ['_hPa', 'hPa'], ['_kPa', 'kPa'], ['_km_h', 'km/h'], ['_m_s', 'm/s'], ['_mm', 'mm'], ['_deg', '°'],
	['_lux', 'lx'], ['_W', 'W'], ['_kWh', 'kWh'], ['_V', 'V'], ['_mV', 'mV'], ['_A', 'A'], ['_dB', 'dB'], ['_km', 'km']
];

/** Returns what a sensor measured, such as "temperature 18.5 °C, humidity 55 %". */
export function readings(d: Data): string {
	const out: string[] = [];
	for (const [key, value] of Object.entries(d)) {
		if (NOT_READINGS.has(key) || value === null || typeof value === 'object') continue;
		const unit = UNITS.find(([end]) => key.endsWith(end));
		const name = (unit ? key.slice(0, -unit[0].length) : key).replaceAll('_', ' ');
		const shown = typeof value === 'number' ? String(Number(value.toFixed(3))).replace('-', '−') : String(value);
		out.push(`${name} ${shown}${unit ? ` ${unit[1]}` : /^(humidity|moisture)/.test(key) ? ' %' : ''}`);
	}
	if (d.battery_ok === 0) out.push('battery low');
	return out.join(', ');
}

/** Aircraft not heard for this long are gone. */
export const AIRCRAFT_MS = 60_000;

/** Returns messages as CSV. The columns are all values that occur. */
export function decodedCSV(list: Decoded[]): string {
	const names = [...new Set(list.flatMap((m) => Object.keys(m.data)))];
	const cell = (v: unknown) => {
		if (v === undefined || v === null) return '';
		let s = typeof v === 'object' ? JSON.stringify(v) : String(v);
		// Spreadsheets would run a text like =1+1, and these texts come from strangers.
		if (typeof v === 'string' && /^[=+\-@\t\r]/.test(s)) s = `'${s}`;
		return /[",\n\r]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
	};
	const rows = list.map((m) => [new Date(m.t).toISOString(), m.kind, m.source, ...names.map((n) => m.data[n])].map(cell).join(','));
	return [['time', 'kind', 'source', ...names].map(cell).join(','), ...rows].join('\n') + '\n';
}
