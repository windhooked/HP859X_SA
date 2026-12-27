import { fromTrace, type Spectrum } from './spectrum';
import type { Identity, Settings } from './types';

export interface Recording {
	name: string;
	label: string;
	started: string;
	identity: Identity;
	sweeps: Spectrum[];
}

/** Reads a recording made by the server, one JSON object per line. */
export async function readRecording(name: string, chunks: AsyncIterable<string>): Promise<Recording> {
	let recording: Recording | null = null;
	let settings: Settings | null = null;
	const line = (text: string) => {
		if (text.trim() === '') return;
		const v = JSON.parse(text);
		if (recording === null) {
			if (v.format !== 'hp859x-recording-1') throw new Error('This is not a recording');
			recording = { name, label: v.label ?? '', started: v.started, identity: v.identity, sweeps: [] };
		} else if (v.settings) {
			settings = v.settings;
		} else if (v.levels && settings) {
			// Single precision keeps long recordings small and is exact to 0.00002 dB.
			const s = fromTrace({ seq: 0, t: v.t, settings, levels: v.levels });
			recording.sweeps.push({ ...s, levels: Float32Array.from(v.levels) });
		}
	};
	let rest = '';
	for await (const chunk of chunks) {
		const lines = (rest + chunk).split('\n');
		rest = lines.pop() ?? '';
		lines.forEach(line);
	}
	// A recording cut short by a power failure ends in half a line.
	try {
		line(rest);
	} catch {
		/* keep what is whole */
	}
	if (recording === null) throw new Error('The recording is empty');
	return recording;
}
