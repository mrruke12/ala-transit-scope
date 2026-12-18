export type Grid = { width:number; height:number; stepMeters:number; originX:number; originY:number; metersPerLonDegree:number; metersPerLatDegree:number; projectionOrigin:{lat:number;lon:number} }
export type Ring = [number,number][]

// Square morphological closing. Padding prevents erosion of the analysis boundary.
function filter(src:Uint8Array,w:number,h:number,r:number,dilate:boolean) {
 const horizontal=new Uint8Array(src.length), out=new Uint8Array(src.length)
 for(let y=0;y<h;y++) {
  let sum=0
  for(let x=-r;x<w+r;x++) {
   if(x+r<w) sum+=src[y*w+x+r] ?? 0
   if(x-r-1>=0) sum-=src[y*w+x-r-1] ?? 0
   if(x>=0&&x<w) horizontal[y*w+x]=Number(dilate ? sum>0 : sum===2*r+1)
  }
 }
 for(let x=0;x<w;x++) {
  let sum=0
  for(let y=-r;y<h+r;y++) {
   if(y+r<h) sum+=horizontal[(y+r)*w+x] ?? 0
   if(y-r-1>=0) sum-=horizontal[(y-r-1)*w+x] ?? 0
   if(y>=0&&y<h) out[y*w+x]=Number(dilate ? sum>0 : sum===2*r+1)
  }
 }
 return out
}

export function exportAreas(g:Grid,seconds:ArrayLike<number>,reachable:ArrayLike<number>,min:number,max:number,gap:number):Ring[] {
 if(![min,max,gap].every(Number.isFinite)||min<0||max<min||gap<0||gap>3000) throw Error('Проверьте диапазон и сглаживание (0–3000 м).')
 const r=Math.ceil(gap/(2*g.stepMeters)), pad=2*r+1,w=g.width+2*pad,h=g.height+2*pad
 let mask=new Uint8Array(w*h)
 for(let y=0;y<g.height;y++) for(let x=0;x<g.width;x++) {
  const i=y*g.width+x
  if(reachable[i]&&Number.isFinite(seconds[i])&&seconds[i]>=min*60&&seconds[i]<=max*60) mask[(y+pad)*w+x+pad]=1
 }
 if(r) mask=filter(filter(mask,w,h,r,true),w,h,r,false)
 const seen=new Uint8Array(mask.length), components:number[][]=[]
 for(let i=0;i<mask.length;i++) if(mask[i]&&!seen[i]) {
  const cells=[i];seen[i]=1
  for(let q=0;q<cells.length;q++) {
   const a=cells[q]!,x=a%w
   for(const b of [x>0?a-1:-1,x<w-1?a+1:-1,a-w,a+w]) if(b>=0&&b<mask.length&&mask[b]&&!seen[b]) {seen[b]=1;cells.push(b)}
  }
  components.push(cells)
 }
 components.sort((a,b)=>b.length-a.length)
 return components.slice(0,6).map(cells=>{
  const edges=new Map<number,number[]>(), stride=w+1
  const add=(a:number,b:number)=>{const list=edges.get(a)??[];list.push(b);edges.set(a,list)}
  for(const i of cells) {
   const x=i%w,y=Math.floor(i/w),a=y*stride+x
   if(!mask[i-w]) add(a,a+1)
   if(!mask[i+1]) add(a+1,a+1+stride)
   if(!mask[i+w]) add(a+1+stride,a+stride)
   if(!mask[i-1]) add(a+stride,a)
  }
  const loops:number[][]=[]
  while(edges.size) {
   const start=edges.keys().next().value!,loop=[start];let a=start,previous=start-1
   do {
    const choices=edges.get(a)!
    const dir=(v:number)=>v===1?0:v===stride?1:v===-1?2:3
    const incoming=dir(a-previous)
    choices.sort((b,c)=>((dir(b-a)-incoming+3)%4)-((dir(c-a)-incoming+3)%4))
    const b=choices.shift()!;if(!choices.length) edges.delete(a)
    previous=a;a=b;loop.push(a)
   } while(a!==start)
   loops.push(loop)
  }
  const area=(loop:number[])=>loop.slice(1).reduce((sum,b,i)=>{const a=loop[i]!;return sum+(a%stride)*Math.floor(b/stride)-(b%stride)*Math.floor(a/stride)},0)
  loops.sort((a,b)=>area(b)-area(a))
  const loop=loops[0]!.slice(0,-1)
  const corners=loop.filter((b,i)=>{const a=loop[(i+loop.length-1)%loop.length]!,c=loop[(i+1)%loop.length]!;return b-a!==c-b})
  return corners.map(v=>[
   g.projectionOrigin.lat+(g.originY+(Math.floor(v/stride)-pad)*g.stepMeters)/g.metersPerLatDegree,
   g.projectionOrigin.lon+(g.originX+(v%stride-pad)*g.stepMeters)/g.metersPerLonDegree,
  ] as [number,number])
 })
}
export function formatAreas(rings:Ring[]) {
 return 'areas='+rings.map(r=>'p'+r.flatMap(p=>p.map(n=>Number(n.toFixed(6)))).join(',')).join('')
}

function distance(p:[number,number],a:[number,number],b:[number,number]) {
 const dx=b[0]-a[0],dy=b[1]-a[1],t=Math.max(0,Math.min(1,((p[0]-a[0])*dx+(p[1]-a[1])*dy)/(dx*dx+dy*dy||1)))
 return Math.hypot(p[0]-a[0]-t*dx,p[1]-a[1]-t*dy)
}
function area(r:Ring) {
 const o=r[0]!
 return r.reduce((s,p,i)=>{const q=r[(i+1)%r.length]!;return s+(p[0]-o[0])*(q[1]-o[1])-(q[0]-o[0])*(p[1]-o[1])},0)
}
function valid(r:Ring) {
 const cross=(a:number[],b:number[],c:number[])=>(b[0]!-a[0]!)*(c[1]!-a[1]!)-(b[1]!-a[1]!)*(c[0]!-a[0]!)
 for(let i=0;i<r.length;i++) for(let j=i+2;j<r.length;j++) {
  if(i===0&&j===r.length-1) continue
  const a=r[i]!,b=r[(i+1)%r.length]!,c=r[j]!,d=r[(j+1)%r.length]!
  if(Math.max(a[0],b[0])<Math.min(c[0],d[0])||Math.max(c[0],d[0])<Math.min(a[0],b[0])||Math.max(a[1],b[1])<Math.min(c[1],d[1])||Math.max(c[1],d[1])<Math.min(a[1],b[1])) continue
  if(cross(a,b,c)*cross(a,b,d)<=0&&cross(c,d,a)*cross(c,d,b)<=0) return false
 }
 return true
}

/** Simplify closed rings in metres; retain winding, avoid self-intersections and >20% area loss/change. */
export function simplifyAreas(rings:Ring[],g:Grid,tolerance:number):Ring[] {
 if(!Number.isFinite(tolerance)||tolerance<0) throw Error('Проверьте точность контура.')
 return rings.map(r=>{
  if(r.length<=3||!tolerance) return r
  const points:Ring=r.map(p=>[(p[0]-g.projectionOrigin.lat)*g.metersPerLatDegree,(p[1]-g.projectionOrigin.lon)*g.metersPerLonDegree])
  let opposite=1
  const fromStart=(i:number)=>Math.hypot(points[i]![0]-points[0]![0],points[i]![1]-points[0]![1])
  for(let i=2;i<r.length;i++) if(fromStart(i)>fromStart(opposite)) opposite=i
  for(let attempt=0;attempt<9;attempt++) {
   const keep=new Set([0,opposite]),stack=[[0,opposite],[opposite,r.length]],eps=tolerance/2**attempt
   while(stack.length) {
    const [a,b]=stack.pop()!;let best=eps,index=-1
    for(let i=a!+1;i<b!;i++) {const d=distance(points[i%r.length]!,points[a!%r.length]!,points[b!%r.length]!);if(d>best){best=d;index=i}}
    if(index>=0){keep.add(index%r.length);stack.push([a!,index],[index,b!])}
   }
   const out=[...keep].sort((a,b)=>a-b).map(i=>r[i]!)
   const rounded=out.map(p=>p.map(n=>Number(n.toFixed(6))) as [number,number])
   const ratio=area(rounded)/area(r)
   if(out.length>=3&&ratio>=.8&&ratio<=1.2&&valid(rounded)) return rounded
  }
  return r
 })
}

export function compactAreas(rings:Ring[],g:Grid,tolerance:number,maxLength:number) {
 if(!Number.isInteger(maxLength)||maxLength<100||maxLength>100000) throw Error('Лимит строки: от 100 до 100000 символов.')
 const simplified=simplifyAreas(rings,g,tolerance),text=formatAreas(simplified)
 if(text.length>maxLength) throw Error(`Получилось ${text.length} символов при лимите ${maxLength}. Увеличьте допустимое отклонение контура или лимит строки.`)
 return {rings:simplified,text,vertices:simplified.reduce((s,r)=>s+r.length,0)}
}
