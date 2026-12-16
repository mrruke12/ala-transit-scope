import * as L from 'leaflet'
import { desktop } from '../wailsjs/go/models'

export const routeColors = ['#2563eb', '#a13ca8', '#dd6b20']

export function drawTrips(group: L.LayerGroup, trips: desktop.RouteComparison[], scenario: 'optimistic' | 'pessimistic', visible: boolean[]) {
  group.clearLayers()
  trips.forEach((comparison, index) => {
    if (!visible[index]) return
    const trip = comparison[scenario]
    if (!trip.reachable) return
    const color = routeColors[index % routeColors.length]
    for (const leg of trip.legs) {
      if (leg.kind === 'wait') continue
      const points = leg.geometry.map(point => L.latLng(point.lat, point.lon))
      if (points.length > 1) {
        L.polyline(points, { color, weight: leg.kind === 'ride' ? 5 : 3,
          dashArray: leg.kind === 'walk' ? '6 6' : undefined, opacity: .9, interactive: false,
        }).addTo(group)
      }
      if (leg.kind === 'ride') {
        for (const [stop, label] of [[leg.fromStop, 'Посадка'], [leg.toStop, 'Высадка']] as const) {
          if (!stop) continue
          const tooltip = document.createElement('span')
          tooltip.textContent = label + ' · ' + stop.name.ru
          L.circleMarker([stop.point.lat, stop.point.lon], {radius:5,color,fillColor:'#fff',fillOpacity:1,weight:2})
            .bindTooltip(tooltip)
            .addTo(group)
        }
      }
    }
  })
}
