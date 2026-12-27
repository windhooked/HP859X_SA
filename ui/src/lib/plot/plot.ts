import { INK } from '#lib/sa/colours';
import { lastX, type Spectrum } from '#lib/sa/spectrum';
import { formatHz, formatSeconds, ticks } from '#lib/sa/units';

export const LEFT = 56;
export const RIGHT = 14;
export const FONT = '11px ui-sans-serif, system-ui, sans-serif';

/** Maps values to a rectangle of the canvas. */
export interface Frame {
	left: number;
	right: number;
	top: number;
	bottom: number;
	/** values at the left and right edge */
	x: [number, number];
	/** values at the bottom and top edge */
	y: [number, number];
}

export const toX = (f: Frame, x: number) =>
	f.left + ((x - f.x[0]) / (f.x[1] - f.x[0])) * (f.right - f.left);
export const fromX = (f: Frame, px: number) =>
	f.x[0] + ((px - f.left) / (f.right - f.left)) * (f.x[1] - f.x[0]);
export const toY = (f: Frame, y: number) =>
	f.bottom - ((y - f.y[0]) / (f.y[1] - f.y[0])) * (f.bottom - f.top);

/** Returns the part of the x axis on display. */
export const visible = (s: Spectrum, view: [number, number] | null): [number, number] =>
	view ?? [s.x0, lastX(s)];

/** Draws in the frame only. */
export function clipped(c: CanvasRenderingContext2D, f: Frame, draw: () => void) {
	c.save();
	c.beginPath();
	c.rect(f.left, f.top, f.right - f.left, f.bottom - f.top);
	c.clip();
	draw();
	c.restore();
}

/** Draws a trace. Where a pixel holds several points it covers all of them. */
export function drawTrace(
	c: CanvasRenderingContext2D,
	f: Frame,
	s: Spectrum,
	levels: ArrayLike<number>,
	colour: string
) {
	const n = levels.length;
	const first = Math.max(0, Math.floor((f.x[0] - s.x0) / s.dx));
	const last = Math.min(n - 1, Math.ceil((f.x[1] - s.x0) / s.dx));
	const dense = (last - first) / (f.right - f.left) > 2;
	c.beginPath();
	c.strokeStyle = colour;
	c.lineWidth = 2;
	c.lineJoin = c.lineCap = 'round';
	let pen = false;
	const to = (x: number, y: number) => {
		// Far outside values would only slow the canvas down.
		const py = Math.min(Math.max(toY(f, y), f.top - 50), f.bottom + 50);
		if (pen) c.lineTo(x, py);
		else c.moveTo(x, py);
		pen = true;
	};
	for (let i = first; i <= last; i++) {
		const x = toX(f, s.x0 + i * s.dx);
		if (Number.isNaN(levels[i])) {
			pen = false;
			continue;
		}
		if (!dense) {
			to(x, levels[i]);
			continue;
		}
		let lo = levels[i];
		let hi = lo;
		const pixel = Math.floor(x);
		while (i < last && Math.floor(toX(f, s.x0 + (i + 1) * s.dx)) === pixel) {
			i++;
			lo = Math.min(lo, levels[i]);
			hi = Math.max(hi, levels[i]);
		}
		to(pixel, hi);
		to(pixel, lo);
	}
	c.stroke();
}

/** Draws the grid lines and labels of the x axis. */
export function drawXAxis(c: CanvasRenderingContext2D, f: Frame, s: Spectrum, labels: boolean) {
	const { at, step } = ticks(f.x[0], f.x[1], (f.right - f.left) / 110);
	c.font = FONT;
	c.textBaseline = 'top';
	c.lineWidth = 1;
	for (const x of at) {
		const px = Math.round(toX(f, x)) + 0.5;
		c.strokeStyle = INK.grid;
		c.beginPath();
		c.moveTo(px, f.top);
		c.lineTo(px, f.bottom);
		c.stroke();
		if (!labels) continue;
		const text = s.kind === 'time' ? formatSeconds(x) : formatHz(x, step / 10);
		const half = c.measureText(text).width / 2;
		c.fillStyle = INK.secondary;
		c.textAlign = 'center';
		c.fillText(text, Math.min(Math.max(px, f.left + half), f.right - half), f.bottom + 7);
	}
}

/** Draws the grid lines and labels of the y axis. */
export function drawYAxis(c: CanvasRenderingContext2D, f: Frame, at: number[], unit: string) {
	c.font = FONT;
	c.textAlign = 'right';
	c.textBaseline = 'middle';
	c.lineWidth = 1;
	at.forEach((y, i) => {
		const py = Math.round(toY(f, y)) + 0.5;
		c.strokeStyle = INK.grid;
		c.beginPath();
		c.moveTo(f.left, py);
		c.lineTo(f.right, py);
		c.stroke();
		c.fillStyle = INK.secondary;
		const text = Number(y.toFixed(2)).toString().replace('-', '−');
		c.fillText(i === at.length - 1 ? `${text} ${unit}` : text, f.left - 8, py);
	});
}

export function drawCrosshair(c: CanvasRenderingContext2D, f: Frame, x: number | null) {
	if (x === null || x < f.x[0] || x > f.x[1]) return;
	const px = Math.round(toX(f, x)) + 0.5;
	c.strokeStyle = INK.secondary;
	c.lineWidth = 1;
	c.beginPath();
	c.moveTo(px, f.top);
	c.lineTo(px, f.bottom);
	c.stroke();
}
