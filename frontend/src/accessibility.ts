import * as L from 'leaflet'
import { desktop } from '../wailsjs/go/models'
import { cellColor, type ColorMode } from './accessibility-colors'
export { color } from './accessibility-colors'

export type Plane = { seconds: Float64Array; scores: Float32Array; reachable: Uint8Array }
export class AccessibilityLayer extends L.Layer {
  private canvas = L.DomUtil.create('canvas', 'accessibility-canvas')
  private mapView?: L.Map
  private frame = 0
  private grid?: desktop.Grid
  private plane?: Plane
  private alpha = .6
  private shown = true
  private inspecting = false
  private colorMode: ColorMode = 'absolute'
  onAdd(map: L.Map): this {
    this.mapView = map
    this.canvas.style.pointerEvents = 'none'
    this.canvas.style.position = 'absolute'
    map.getPane('overlayPane')!.appendChild(this.canvas)
    map.on('moveend zoomend resize', this.schedule, this)
    map.on('zoomstart', this.hide, this)
    map.on('click', this.inspect, this)
    this.schedule()
    return this
  }
  onRemove(map: L.Map): this {
    cancelAnimationFrame(this.frame)
    map.off('moveend zoomend resize', this.schedule, this)
    map.off('zoomstart', this.hide, this)
    map.off('click', this.inspect, this)
    this.canvas.remove()
    this.mapView = undefined
    return this
  }
  setColorMode(mode: ColorMode) {
    if (this.colorMode === mode) return
    this.colorMode = mode
    this.mapView?.closePopup()
    this.schedule()
  }
  setInspecting(enabled: boolean) { this.inspecting = enabled }
  refresh() { this.schedule() }
  setData(grid?: desktop.Grid, plane?: Plane) {
    this.grid = grid
    this.plane = plane
    this.schedule()
  }
  setAppearance(opacity: number, visible: boolean) {
    this.alpha = opacity
    this.shown = visible
    this.canvas.style.opacity = String(opacity)
    this.canvas.style.display = visible ? '' : 'none'
    this.schedule()
  }
  private hide() { this.canvas.style.visibility = 'hidden' }
  private schedule() {
    cancelAnimationFrame(this.frame)
    this.frame = requestAnimationFrame(() => this.draw())
  }
  private draw() {
    const map = this.mapView
    if (!map) return
    const size = map.getSize()
    const ratio = Math.min(devicePixelRatio || 1, 2)
    this.canvas.width = Math.round(size.x * ratio)
    this.canvas.height = Math.round(size.y * ratio)
    this.canvas.style.width = size.x + 'px'
    this.canvas.style.height = size.y + 'px'
    this.canvas.style.opacity = String(this.alpha)
    L.DomUtil.setPosition(this.canvas, map.containerPointToLayerPoint([0, 0]))
    const ctx = this.canvas.getContext('2d')!
    ctx.scale(ratio, ratio)
    this.canvas.style.visibility = ''
    if (!this.grid || !this.plane || !this.shown) return
    const g = this.grid
    const bounds = map.getBounds()
    const col = (lon: number) => ((lon - g.projectionOrigin.lon) * g.metersPerLonDegree - g.originX) / g.stepMeters
    const row = (lat: number) => ((lat - g.projectionOrigin.lat) * g.metersPerLatDegree - g.originY) / g.stepMeters
    const left = Math.max(0, Math.floor(col(bounds.getWest())))
    const right = Math.min(g.width, Math.ceil(col(bounds.getEast())))
    const south = Math.max(0, Math.floor(row(bounds.getSouth())))
    const north = Math.min(g.height, Math.ceil(row(bounds.getNorth())))
    const x: number[] = []
    for (let c = left; c <= right; c++) {
      const lon = g.projectionOrigin.lon + (g.originX + c * g.stepMeters) / g.metersPerLonDegree
      x.push(map.latLngToContainerPoint([g.projectionOrigin.lat, lon]).x)
    }
    for (let r = south; r < north; r++) {
      const latitude = (row: number) => g.projectionOrigin.lat + (g.originY + row * g.stepMeters) / g.metersPerLatDegree
      const top = map.latLngToContainerPoint([latitude(r + 1), g.projectionOrigin.lon]).y
      const bottom = map.latLngToContainerPoint([latitude(r), g.projectionOrigin.lon]).y
      for (let c = left; c < right; c++) {
        const index = r * g.width + c
        ctx.fillStyle = cellColor(this.colorMode, this.plane.seconds[index], this.plane.scores[index], !!this.plane.reachable[index])
        ctx.fillRect(x[c-left], top, Math.ceil(x[c-left+1]-x[c-left]), Math.ceil(bottom-top))
      }
    }
  }
  private inspect(e: L.LeafletMouseEvent) {
    if (!this.inspecting || !this.grid || !this.plane || !this.shown) return
    const g = this.grid
    const c = Math.floor(((e.latlng.lng-g.projectionOrigin.lon)*g.metersPerLonDegree-g.originX)/g.stepMeters)
    const r = Math.floor(((e.latlng.lat-g.projectionOrigin.lat)*g.metersPerLatDegree-g.originY)/g.stepMeters)
    if(c < 0 || r < 0 || c >= g.width || r >= g.height) return
    const i = r*g.width+c
    const text = this.plane.reachable[i]
      ? (this.plane.seconds[i]/60).toFixed(1) + ' мин' + (this.colorMode === 'relative' ? ' · ' + (this.plane.scores[i]*100).toFixed(0) + '%' : '')
      : 'Недостижимо'
    L.popup().setLatLng(e.latlng).setContent(text).openOn(this.mapView!)
  }
}
