// The JSON that the server sends and takes; see pkg/saweb and pkg/analyzer.

export interface Settings {
	centerHz: number;
	spanHz: number;
	startHz: number;
	stopHz: number;
	refLevel: number;
	/** 0 on the linear scale */
	dbPerDiv: number;
	attenDb: number;
	rbwHz: number;
	vbwHz: number;
	sweepS: number;
	detector: string;
}

/** Settings to change. -1 couples attenDb, rbwHz, vbwHz and sweepS ("auto"). */
export type Change = Partial<Settings> & { preset?: boolean };

export interface Identity {
	model: string;
	serial: string;
	firmware: string;
}

export interface ScanRequest {
	startHz: number;
	stopHz: number;
	sweeps: number;
	rbwHz?: number;
}

export interface ServerState {
	connected: boolean;
	error?: string;
	link: string;
	emulator: boolean;
	minAttenDb: number;
	identity: Identity;
	settings: Settings;
	running: boolean;
	released: boolean;
	recording?: { name: string; since: number; sweeps: number };
	scan?: ScanRequest & { done: number };
}

export interface Trace {
	seq: number;
	/** milliseconds since 1970 */
	t: number;
	settings: Settings;
	levels: number[];
}

export interface Scan {
	startHz: number;
	stepHz: number;
	t: number;
	settings: Settings;
	levels: number[];
}

export interface ScanPart {
	first: number;
	stepHz: number;
	levels: number[];
}

export interface StoredFile {
	name: string;
	bytes: number;
	modified: number;
}
