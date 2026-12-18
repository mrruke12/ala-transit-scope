import { test } from 'node:test'
import assert from 'node:assert/strict'
import { exportAreas, formatAreas, compactAreas } from './export-areas.ts'
const grid=(width,height=1)=>({width,height,stepMeters:100,originX:0,originY:0,metersPerLonDegree:100,metersPerLatDegree:100,projectionOrigin:{lat:0,lon:0}})
test('range includes boundaries and excludes unreachable cells',()=>{
 assert.equal(exportAreas(grid(5),[300,900,901,600,299],[1,1,1,0,1],5,15,0).length,1)
 assert.deepEqual(exportAreas(grid(1),[600],[0],5,15,0),[])
})
test('closing joins a narrow gap and preserves boundary cells',()=>{
 const args=[grid(5),[600,600,0,600,600],[1,1,0,1,1],5,15]
 assert.equal(exportAreas(...args,0).length,2)
 const rings=exportAreas(...args,200)
 assert.equal(rings.length,1)
 assert.equal(Math.min(...rings[0].map(p=>p[1])),0)
 assert.equal(Math.max(...rings[0].map(p=>p[1])),5)
})
test('exports at most six components and lat/lon format',()=>{
 const r=exportAreas(grid(15),Array(15).fill(600),Array.from({length:15},(_,i)=>i%2===0?1:0),5,15,0)
 assert.equal(r.length,6)
 assert.equal(formatAreas([[[43.1,76.2],[43.3,76.4],[43.5,76.6]]]),'areas=p43.1,76.2,43.3,76.4,43.5,76.6')
})
test('holes produce one external contour',()=>{
 const r=exportAreas(grid(3,3),Array(9).fill(600),[1,1,1,1,0,1,1,1,1],5,15,0)
 assert.equal(r.length,1)
 assert.equal(r[0].length,4)
})
test('simplifies dense contour, keeps area and enforces string budget',()=>{
 const ring=Array.from({length:360},(_,i)=>[10+Math.cos(i*Math.PI/180)*10,10+Math.sin(i*Math.PI/180)*10])
 const result=compactAreas([ring],grid(30,30),100,2000)
 assert.ok(result.vertices<20)
 assert.ok(result.vertices>=3)
 assert.ok(result.text.length<2000)
 assert.throws(()=>compactAreas([ring],grid(30,30),0,100),/лимите/)
})
