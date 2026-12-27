import { sameAxis, toDBm, toMilliwatts, type Spectrum } from './spectrum';

/** Keeps the highest, lowest and average levels of the sweeps on one axis. */
export class Hold {
	sweeps = 0;
	max = new Float64Array(0);
	min = new Float64Array(0);
	average = new Float64Array(0);
	#power = new Float64Array(0);
	#averaged = 0;
	#last: Spectrum | null = null;

	reset() {
		this.#last = null;
		this.sweeps = this.#averaged = 0;
	}

	/** Adds a sweep. The average is of power, over about the last count sweeps. */
	add(s: Spectrum, count: number) {
		if (this.#last === null || !sameAxis(this.#last, s)) {
			const n = s.levels.length;
			this.sweeps = this.#averaged = 0;
			this.max = new Float64Array(n).fill(-Infinity);
			this.min = new Float64Array(n).fill(Infinity);
			this.average = new Float64Array(n);
			this.#power = new Float64Array(n);
		}
		this.#last = s;
		this.sweeps++;
		this.#averaged = Math.min(this.#averaged + 1, Math.max(count, 1));
		const part = 1 / this.#averaged;
		for (let i = 0; i < s.levels.length; i++) {
			const l = s.levels[i];
			this.max[i] = Math.max(this.max[i], l);
			this.min[i] = Math.min(this.min[i], l);
			this.#power[i] += (toMilliwatts(l) - this.#power[i]) * part;
			this.average[i] = toDBm(this.#power[i]);
		}
	}
}
