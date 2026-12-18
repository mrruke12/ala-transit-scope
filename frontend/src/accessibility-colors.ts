export type ColorMode = 'relative' | 'absolute'
export const unreachableColor = '#87918e'

const timeStops = [
  { seconds: 900, rgb: [34, 197, 94], label: '0–15' },
  { seconds: 1500, rgb: [234, 179, 8], label: '25' },
  { seconds: 2400, rgb: [249, 115, 22], label: '40' },
  { seconds: 3300, rgb: [239, 68, 68], label: '55' },
  { seconds: 4200, rgb: [147, 51, 234], label: '70+' },
] as const
const rgb = (values: readonly number[]) => 'rgb(' + values.join(',') + ')'

export const absoluteLegend = timeStops.map((stop, index) => ({
  label: stop.label,
  percent: index === 0 ? 0 : stop.seconds / 48,
}))
export const absoluteGradient = 'linear-gradient(to right,' +
  rgb(timeStops[0].rgb) + ' 0%,' +
  timeStops.map(stop => rgb(stop.rgb) + ' ' + stop.seconds / 48 + '%').join(',') + ')'

export function color(score: number, reachable: boolean): string {
  if (!reachable || !Number.isFinite(score)) return unreachableColor
  const value = Math.max(0, Math.min(1, score))
  return value < .5
    ? 'rgb(215,' + Math.round(73 + value * 318) + ',65)'
    : 'rgb(' + Math.round(215 - (value - .5) * 340) + ',232,65)'
}

// The fixed scale is independent of the selected area and normalization.
export function absoluteColor(seconds: number, reachable: boolean): string {
  if (!reachable || !Number.isFinite(seconds) || seconds < 0) return unreachableColor
  if (seconds <= timeStops[0].seconds) return rgb(timeStops[0].rgb)
  for (let index = 1; index < timeStops.length; index++) {
    const left = timeStops[index - 1]
    const right = timeStops[index]
    if (seconds <= right.seconds) {
      const fraction = (seconds - left.seconds) / (right.seconds - left.seconds)
      return rgb(left.rgb.map((channel, j) => Math.round(channel + (right.rgb[j] - channel) * fraction)))
    }
  }
  return rgb(timeStops[timeStops.length - 1].rgb)
}
export function cellColor(mode: ColorMode, seconds: number, score: number, reachable: boolean): string {
  return mode === 'absolute' ? absoluteColor(seconds, reachable) : color(score, reachable)
}
