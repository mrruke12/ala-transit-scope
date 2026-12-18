import { ref, watch } from 'vue'
import * as L from 'leaflet'
import 'leaflet/dist/leaflet.css'
import { drawTrips } from './routes-map'
import { AccessibilityLayer } from './accessibility'
import { desktop } from '../wailsjs/go/models'

export function useTargets() {
  const targets = ref<desktop.Target[]>([])
  const area = ref<desktop.Bounds>()
  const mapError=ref('')
  const overlay = new AccessibilityLayer()
  const selecting = ref(true)
  const choosingOrigin = ref(false)
  const origin = ref<desktop.Point>()
  const routeGroup = L.layerGroup()
  let originMarker: L.Marker | undefined
  let map: L.Map
  const markers: L.Marker[] = []
  function setOrigin(point: desktop.Point) {
    origin.value = point
    originMarker?.remove()
    originMarker = L.marker([point.lat, point.lon], {
      draggable:true, icon:L.divIcon({className:'origin-marker',html:'●',iconSize:[26,26]}),
    }).addTo(map)
    originMarker.on('dragend',()=>{
      const p=originMarker!.getLatLng()
      setOrigin(new desktop.Point({lat:p.lat,lon:p.lng}))
    })
  }
  function render() {
    for (const marker of markers) marker.remove()
    markers.length = 0
    targets.value.forEach((target, i) => {
      const marker = L.marker([target.point.lat, target.point.lon], {
        draggable: true,
        icon: L.divIcon({ className: 'goal-marker', html: String(i + 1), iconSize: [28, 28] }),
      }).addTo(map)
      marker.on('dragend', () => {
        const p = marker.getLatLng()
        target.point = new desktop.Point({ lat: p.lat, lon: p.lng })
      })
      markers.push(marker)
    })
  }
  watch(selecting, value => { overlay.setInspecting(!value && !choosingOrigin.value); if(value) choosingOrigin.value=false })
  watch(choosingOrigin, value => { if(value) selecting.value=false; overlay.setInspecting(!value && !selecting.value) })
  watch(targets, () => { if (map) render() }, { deep: true })
  return {
    targets, area, mapError, overlay, selecting, choosingOrigin, origin,
    drawRoutes(trips: desktop.RouteComparison[], scenario: 'optimistic'|'pessimistic', visible:boolean[]) {
      drawTrips(routeGroup,trips,scenario,visible)
    },
    clearOrigin() { origin.value=undefined;originMarker?.remove();originMarker=undefined;routeGroup.clearLayers() },
    mount(element: HTMLElement) {
      map = L.map(element).setView([43.25, 76.92], 12)
      overlay.addTo(map)
      routeGroup.addTo(map)
      L.tileLayer('/map-tiles/{z}/{x}/{y}.png', {
        maxZoom: 19, attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap contributors</a>',
      }).on('loading',()=>{mapError.value=''})
        .on('tileerror',()=>{mapError.value='Не удалось загрузить подложку карты.'}).addTo(map)
      map.on('click', e => {
        if (choosingOrigin.value) {
          setOrigin(new desktop.Point({lat:e.latlng.lat,lon:e.latlng.lng}))
          return
        }
        if (!selecting.value || targets.value.length >= 3) return
        targets.value.push(new desktop.Target({
          id: crypto.randomUUID(), name: 'Цель ' + (targets.value.length + 1),
          point: { lat: e.latlng.lat, lon: e.latlng.lng }, weight: 1,
        }))
      })
    },
    fit(bounds: desktop.Bounds) {
      map.fitBounds([[bounds.min.lat, bounds.min.lon], [bounds.max.lat, bounds.max.lon]])
    },
    selectArea() {
      const b = map.getBounds()
      area.value = new desktop.Bounds({ min: {lat:b.getSouth(),lon:b.getWest()}, max:{lat:b.getNorth(),lon:b.getEast()} })
    },
    destroy() { map?.remove() },
  }
}
