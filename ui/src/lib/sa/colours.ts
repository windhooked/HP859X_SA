/** The colour of each trace, always the same whatever else is shown. */
export const TRACE_COLOURS = {
	live: '#338ced',
	max: '#e76624',
	average: '#00a888',
	reference: '#d28e05',
	math: '#e24d8b',
	min: '#0aac23'
} as const;

export const INK = {
	surface: '#191919',
	text: '#efefef',
	secondary: '#9c9c9c',
	grid: '#2c2c2c',
	critical: '#dc3c3d'
} as const;

// One hue, dark for low levels and light for high ones.
const RAMP = [
	[0x12, 0x18, 0x22],
	[0x0e, 0x3d, 0x7e],
	[0x1f, 0x6a, 0xc4],
	[0x5a, 0xa3, 0xf0],
	[0xcc, 0xe3, 0xfd]
];

/** 256 colours as the pixels of an ImageData on a little-endian computer. */
export const WATERFALL = Uint32Array.from({ length: 256 }, (_, i) => {
	const at = (i / 255) * (RAMP.length - 1);
	const k = Math.min(Math.floor(at), RAMP.length - 2);
	const [r, g, b] = RAMP[k].map((c, j) => Math.round(c + (at - k) * (RAMP[k + 1][j] - c)));
	return ((255 << 24) | (b << 16) | (g << 8) | r) >>> 0;
});

export const WATERFALL_CSS = `linear-gradient(to top, ${RAMP.map((c) => `rgb(${c.join(' ')})`).join(', ')})`;
