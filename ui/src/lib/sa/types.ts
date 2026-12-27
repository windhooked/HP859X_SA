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
	/** missing when saweb has no receiver */
	receiver?: ReceiverState;
}

export type Mode = 'AM' | 'NFM' | 'WFM' | 'USB' | 'LSB';

export type Modulation = 'BPSK' | 'QPSK' | 'PI4' | '8PSK' | '16QAM' | '64QAM' | '2FSK' | '4FSK' | 'OOK';

export interface ReceiverSettings {
	/** the analyzer's IF output, or an antenna */
	path: 'if' | 'antenna';
	centerHz: number;
	listenHz: number;
	rateHz: number;
	mode: Mode;
	bandwidthHz: number;
	/** -200 is off */
	squelchDb: number;
	autoGain: boolean;
	gainDb: number;
	mirrored: boolean;
	ppm: number;
	/** whether the digital signal is measured, and as what */
	analyse: boolean;
	modulation: Modulation;
	symbolRate: number;
	rollOff: number;
	widthHz: number;
	/** what is decoded; empty for nothing */
	decode: DecodeKind | '';
}

export type ReceiverChange = Partial<ReceiverSettings> & { on?: boolean };

export interface ReceiverState extends ReceiverSettings {
	link: string;
	on: boolean;
	connected: boolean;
	error?: string;
	tuner?: string;
	recording?: { name: string; seconds: number; bytes: number };
	/** what each kind needs, and whether it is there */
	decoders: { kind: DecodeKind; name?: string; found: boolean }[];
	decodeError?: string;
}

export type DecodeKind = 'sensors' | 'aircraft' | 'pagers';

/** A decoded message. The data is as the decoder gives it: names and values. */
export interface Decoded {
	t: number;
	kind: DecodeKind;
	/** tells the transmitters apart */
	source: string;
	data: Record<string, unknown>;
}

/** A short piece of what the receiver gets; levels are in dB below full scale. */
export interface Reception {
	t: number;
	centerHz: number;
	rateHz: number;
	/** base64, a byte for each point: 0 is -127.5 dB and each step 0.5 dB */
	spectrum: string;
	levelDb: number;
	open: boolean;
	overload: boolean;
}

/** A measurement of a digital signal. Points and eyes are in thousandths. */
export interface DigitalResult {
	t: number;
	listenHz: number;
	modulation: Modulation;
	/** the settings match the signal */
	locked: boolean;
	errorPct: number;
	peakPct: number;
	offsetHz: number;
	symbolRate: number;
	deviationHz?: number;
	depthDb?: number;
	symbols: number;
	/** I and Q in turn */
	points?: number[];
	eye: number[][];
	eyeQ?: number[][];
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
