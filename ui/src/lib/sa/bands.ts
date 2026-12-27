import { formatHz, parseHz } from './units';

/** A named range of frequencies, shown above the spectrum. */
export interface BandLabel {
	fromHz: number;
	toHz: number;
	name: string;
}

const M = 1e6;
const range = (from: number, to: number, name: string): BandLabel => ({
	fromHz: Math.round(from * M),
	toHz: Math.round(to * M),
	name
});

/** Common uses in ITU Region 1. They are a guide; national tables differ. */
export const DEFAULT_BANDS: BandLabel[] = [
	range(0.5265, 1.6065, 'AM radio'),
	range(26.965, 27.405, 'CB'),
	range(87.5, 108, 'FM radio'),
	range(108, 137, 'Aircraft'),
	range(144, 146, '2 m amateur'),
	range(156, 162.05, 'Marine'),
	range(174, 230, 'TV and DAB'),
	range(380, 400, 'TETRA'),
	range(430, 440, '70 cm amateur'),
	range(470, 694, 'UHF TV'),
	range(791, 821, 'LTE 800 down'),
	range(832, 862, 'LTE 800 up'),
	range(880, 915, 'GSM 900 up'),
	range(925, 960, 'GSM 900 down'),
	range(1559, 1610, 'GPS and GNSS'),
	range(1710, 1785, '1800 up'),
	range(1805, 1880, '1800 down'),
	range(1880, 1900, 'DECT'),
	range(1920, 1980, '2100 up'),
	range(2110, 2170, '2100 down'),
	range(2400, 2483.5, 'Wi-Fi and ISM'),
	range(2500, 2690, 'LTE 2600'),
	range(3300, 3800, '5G'),
	range(5150, 5350, 'Wi-Fi 5 GHz'),
	range(5470, 5725, 'Wi-Fi 5 GHz'),
	range(5725, 5875, 'ISM 5.8 GHz'),
	range(10700, 12750, 'Satellite TV')
];

/** Reads lines like "87.5 MHz, 108 MHz, FM radio". */
export function parseBands(text: string): BandLabel[] {
	return text
		.split('\n')
		.flatMap((line, i) => {
			if (line.trim() === '') return [];
			const [from, to, ...name] = line.split(/[,;\t]/);
			const fromHz = parseHz(from ?? '');
			const toHz = parseHz(to ?? '');
			const label = name.join(',').trim();
			if (fromHz === null || toHz === null || toHz <= fromHz || !label) {
				throw new Error(`Line ${i + 1}: write a start, a stop and a name, like "87.5 MHz, 108 MHz, FM radio"`);
			}
			return [{ fromHz, toHz, name: label }];
		})
		.sort((a, b) => a.fromHz - b.fromHz);
}

export const formatBands = (bands: BandLabel[]) =>
	bands.map((b) => `${formatHz(b.fromHz)}, ${formatHz(b.toHz)}, ${b.name}`).join('\n');
