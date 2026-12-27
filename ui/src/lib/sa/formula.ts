// Trace math: formulas such as "A - R + 3" or "smooth(max - avg, 9)". Levels are
// in dB, so a difference of traces is a ratio.

export type Value = number | ArrayLike<number>;
export type Formula = (traces: Record<string, ArrayLike<number> | undefined>) => Value;

function zip(a: Value, b: Value, op: (a: number, b: number) => number): Value {
	if (typeof a === 'number' && typeof b === 'number') return op(a, b);
	const n = typeof a === 'number' ? (b as ArrayLike<number>).length : a.length;
	const out = new Float64Array(n);
	for (let i = 0; i < n; i++) {
		out[i] = op(typeof a === 'number' ? a : a[i], typeof b === 'number' ? b : b[i]);
	}
	return out;
}

const power = (sign: 1 | -1) => (a: number, b: number) =>
	10 * Math.log10(Math.max(10 ** (a / 10) + sign * 10 ** (b / 10), 1e-20));

function smooth(a: Value, width: Value): Value {
	if (typeof a === 'number') return a;
	if (typeof width !== 'number' || width < 1) throw new Error('smooth() needs a trace and a number of points');
	const half = Math.floor(width / 2);
	const out = new Float64Array(a.length);
	for (let i = 0; i < a.length; i++) {
		let sum = 0;
		let n = 0;
		for (let k = Math.max(0, i - half); k <= Math.min(a.length - 1, i + half); k++) {
			if (Number.isNaN(a[k])) continue;
			sum += a[k];
			n++;
		}
		out[i] = n === 0 ? NaN : sum / n;
	}
	return out;
}

const FUNCTIONS: Record<string, { args: number; do: (...v: Value[]) => Value }> = {
	abs: { args: 1, do: (a) => zip(a, 0, Math.abs) },
	min: { args: 2, do: (a, b) => zip(a, b, Math.min) },
	max: { args: 2, do: (a, b) => zip(a, b, Math.max) },
	psum: { args: 2, do: (a, b) => zip(a, b, power(1)) },
	pdiff: { args: 2, do: (a, b) => zip(a, b, power(-1)) },
	smooth: { args: 2, do: smooth }
};

const OPERATORS: Record<string, (a: number, b: number) => number> = {
	'+': (a, b) => a + b,
	'-': (a, b) => a - b,
	'*': (a, b) => a * b,
	'/': (a, b) => a / b
};

/** Compiles a formula over the named traces. Throws an Error that explains a mistake. */
export function parseFormula(text: string, names: string[]): Formula {
	const tokens = text.match(/\d+\.?\d*|\.\d+|[A-Za-z]+|\S/g) ?? [];
	let at = 0;
	const next = (expected?: string) => {
		const t = tokens[at++];
		if (t === undefined) throw new Error('The formula ends too early');
		if (expected && t !== expected) throw new Error(`Expected "${expected}" instead of "${t}"`);
		return t;
	};

	const binary = (symbols: string, operand: () => Formula) => (): Formula => {
		let left = operand();
		while (tokens[at] !== undefined && symbols.includes(tokens[at])) {
			const op = OPERATORS[next()];
			const [a, b] = [left, operand()];
			left = (t) => zip(a(t), b(t), op);
		}
		return left;
	};

	const factor = (): Formula => {
		const t = next();
		if (t === '-') {
			const a = factor();
			return (traces) => zip(0, a(traces), OPERATORS['-']);
		}
		if (t === '(') {
			const inside = sum();
			next(')');
			return inside;
		}
		if (/^[\d.]/.test(t) && t !== '.') return () => Number(t);
		if (tokens[at] === '(' && Object.hasOwn(FUNCTIONS, t.toLowerCase())) {
			const f = FUNCTIONS[t.toLowerCase()];
			next('(');
			const args = [sum()];
			while (args.length < f.args) {
				next(',');
				args.push(sum());
			}
			next(')');
			return (traces) => f.do(...args.map((a) => a(traces)));
		}
		const name = names.find((n) => n.toLowerCase() === t.toLowerCase());
		if (!name) throw new Error(`Unknown name "${t}"`);
		return (traces) => {
			const trace = traces[name];
			if (!trace) throw new Error(`There is no trace ${name} yet`);
			return trace;
		};
	};
	const sum = binary('+-', binary('*/', factor));

	const formula = sum();
	if (at < tokens.length) throw new Error(`Did not expect "${tokens[at]}"`);
	return formula;
}
