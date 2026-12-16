type Point = [number, number]

type RouteType = 
    | 0 // bus
    | 1 // trolleybus
    | 2 // metro


type Stop = {
    id: number
    name: {
        ru: string
        kk: string
        en: string
    },
    point: Point
    routes: number[]
}

type Route = {
    id: number
    typeId: RouteType
    name: {
        ru: string
        kk: string
        en: string
    },
    directions: Direction[]
}

type DirectionStop = {
    stopId: number
    lineIndex: number
    offsetDistance: number
    distance: number
    longitude: number
    latitude: number
}

type Direction = {
    index: number
    line: Point[]
    distance: number
    stops: DirectionStop[]
    ladId: number
}

/*
    routes.json содержит 
    Route[]

    stops.json содержит 
    Stop[]
*/