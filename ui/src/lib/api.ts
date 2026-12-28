import type { SatelliteList, SatellitePass, Scan, StoredFile } from './sa/types';

async function call(method: string, path: string, body?: string): Promise<Response> {
	let r: Response;
	try {
		r = await fetch(`/api/${path}`, { method, body });
	} catch {
		throw new Error('The saweb program does not answer');
	}
	if (r.ok) return r;
	const text = await r.text();
	let why = text;
	try {
		why = JSON.parse(text).error ?? text;
	} catch {
		/* not from the API */
	}
	throw new Error(why ? why[0].toUpperCase() + why.slice(1) : `Error ${r.status}`);
}

const file = (kind: string, name: string) => `files/${kind}/${encodeURIComponent(name)}`;

export type SavedKind = 'limits' | 'references' | 'scans' | 'labels';

export const api = {
	post: async (path: string, body?: unknown) => {
		await call('POST', path, body === undefined ? undefined : JSON.stringify(body));
	},
	delete: async (path: string) => {
		await call('DELETE', path);
	},
	lastScan: async (): Promise<Scan | null> => (await call('GET', 'scan')).json(),
	satellites: async (): Promise<SatelliteList> => (await call('GET', 'satellites')).json(),
	passes: async (): Promise<SatellitePass[]> => (await call('GET', 'satellites/passes')).json(),
	/** The satellite's pass that is under way or comes next, with its path. */
	nextPass: async (number: number): Promise<SatellitePass | null> => (await call('GET', `satellites/${number}/pass`)).json(),
	list: async (kind: SavedKind | 'recordings' | 'iq'): Promise<StoredFile[]> => (await call('GET', `files/${kind}`)).json(),
	load: async <T>(kind: SavedKind, name: string): Promise<T> => (await call('GET', file(kind, name))).json(),
	save: async (kind: SavedKind, name: string, item: unknown) => {
		await call('PUT', file(kind, name), JSON.stringify(item));
	},
	remove: async (kind: SavedKind | 'recordings' | 'iq', name: string) => {
		await call('DELETE', file(kind, name));
	},
	recordingURL: (name: string) => `/api/${file('recordings', name)}`,
	iqURL: (name: string) => `/api/${file('iq', name)}`,
	/** Reads a recording piece by piece, as it can be large. */
	async *recording(name: string): AsyncGenerator<string> {
		const r = await call('GET', file('recordings', name));
		const reader = r.body!.pipeThrough(new TextDecoderStream()).getReader();
		for (;;) {
			const { done, value } = await reader.read();
			if (done) return;
			yield value;
		}
	}
};
