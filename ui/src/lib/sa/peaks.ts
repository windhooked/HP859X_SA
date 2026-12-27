import type { Spectrum } from './spectrum';

/**
 * Returns the points that are peaks, highest first. A peak is at or above
 * threshold, and the level rises to it and falls from it by at least excursion dB.
 */
export function findPeaks(s: Spectrum, threshold: number, excursion: number, max = 20): number[] {
	const found: number[] = [];
	const l = s.levels;
	let low = l[0];
	let top = -1; // the candidate, while the level is rising
	for (let i = 1; i < l.length; i++) {
		if (top < 0) {
			low = Math.min(low, l[i]);
			if (l[i] - low >= excursion) top = i;
		} else if (l[i] > l[top]) {
			top = i;
		} else if (l[top] - l[i] >= excursion) {
			// A flat top counts from its middle.
			let end = top;
			while (l[end + 1] === l[top]) end++;
			if (l[top] >= threshold) found.push((top + end) >> 1);
			low = l[i];
			top = -1;
		}
	}
	return found.sort((a, b) => l[b] - l[a]).slice(0, max);
}

/** Returns the highest point. */
export function highest(levels: ArrayLike<number>): number {
	let best = 0;
	for (let i = 1; i < levels.length; i++) if (levels[i] > levels[best]) best = i;
	return best;
}
