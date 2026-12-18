export namespace desktop {
	
	export class Bounds {
	    min: Point;
	    max: Point;
	
	    static createFrom(source: any = {}) {
	        return new Bounds(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.min = this.convertValues(source["min"], Point);
	        this.max = this.convertValues(source["max"], Point);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Point {
	    lat: number;
	    lon: number;
	
	    static createFrom(source: any = {}) {
	        return new Point(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.lat = source["lat"];
	        this.lon = source["lon"];
	    }
	}
	export class Target {
	    id: string;
	    name: string;
	    point: Point;
	    weight: number;
	
	    static createFrom(source: any = {}) {
	        return new Target(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.point = this.convertValues(source["point"], Point);
	        this.weight = source["weight"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AnalysisRequest {
	    targets: Target[];
	    area?: Bounds;
	    cellSizeMeters: number;
	    maxCells: number;
	    aggregation: string;
	    workers: number;
	    viewRevision: string;
	
	    static createFrom(source: any = {}) {
	        return new AnalysisRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.targets = this.convertValues(source["targets"], Target);
	        this.area = this.convertValues(source["area"], Bounds);
	        this.cellSizeMeters = source["cellSizeMeters"];
	        this.maxCells = source["maxCells"];
	        this.aggregation = source["aggregation"];
	        this.workers = source["workers"];
	        this.viewRevision = source["viewRevision"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Scale {
	    available: boolean;
	    minSeconds: number;
	    maxSeconds: number;
	
	    static createFrom(source: any = {}) {
	        return new Scale(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.minSeconds = source["minSeconds"];
	        this.maxSeconds = source["maxSeconds"];
	    }
	}
	export class Grid {
	    width: number;
	    height: number;
	    bounds: Bounds;
	    originX: number;
	    originY: number;
	    stepMeters: number;
	    projectionOrigin: Point;
	    metersPerLonDegree: number;
	    metersPerLatDegree: number;
	
	    static createFrom(source: any = {}) {
	        return new Grid(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.width = source["width"];
	        this.height = source["height"];
	        this.bounds = this.convertValues(source["bounds"], Bounds);
	        this.originX = source["originX"];
	        this.originY = source["originY"];
	        this.stepMeters = source["stepMeters"];
	        this.projectionOrigin = this.convertValues(source["projectionOrigin"], Point);
	        this.metersPerLonDegree = source["metersPerLonDegree"];
	        this.metersPerLatDegree = source["metersPerLatDegree"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Config {
	    simplifiedWalking: boolean;
	    walkKmh: number;
	    busKmh: number;
	    trolleybusKmh: number;
	    metroKmh: number;
	    minWaitMinutes: number;
	    maxWaitMinutes: number;
	    maxTripMinutes: number;
	    transferRadiusMeters: number;
	    accessRadiusMeters: number;
	    cellSizeMeters: number;
	    walkingFactor: number;
	    workers: number;
	    maxCells: number;
	    aggregation: string;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.simplifiedWalking = source["simplifiedWalking"];
	        this.walkKmh = source["walkKmh"];
	        this.busKmh = source["busKmh"];
	        this.trolleybusKmh = source["trolleybusKmh"];
	        this.metroKmh = source["metroKmh"];
	        this.minWaitMinutes = source["minWaitMinutes"];
	        this.maxWaitMinutes = source["maxWaitMinutes"];
	        this.maxTripMinutes = source["maxTripMinutes"];
	        this.transferRadiusMeters = source["transferRadiusMeters"];
	        this.accessRadiusMeters = source["accessRadiusMeters"];
	        this.cellSizeMeters = source["cellSizeMeters"];
	        this.walkingFactor = source["walkingFactor"];
	        this.workers = source["workers"];
	        this.maxCells = source["maxCells"];
	        this.aggregation = source["aggregation"];
	    }
	}
	export class JobStatus {
	    id: string;
	    revision: string;
	    state: string;
	    stage: string;
	    done: number;
	    total: number;
	    fraction: number;
	    elapsedMilliseconds: number;
	    stale: boolean;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new JobStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.revision = source["revision"];
	        this.state = source["state"];
	        this.stage = source["stage"];
	        this.done = source["done"];
	        this.total = source["total"];
	        this.fraction = source["fraction"];
	        this.elapsedMilliseconds = source["elapsedMilliseconds"];
	        this.stale = source["stale"];
	        this.error = source["error"];
	    }
	}
	export class AnalysisResult {
	    status: JobStatus;
	    settings: Config;
	    request: AnalysisRequest;
	    grid?: Grid;
	    aggregateScale?: Scale;
	    targetScales: Scale[];
	    searches: number;
	
	    static createFrom(source: any = {}) {
	        return new AnalysisResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = this.convertValues(source["status"], JobStatus);
	        this.settings = this.convertValues(source["settings"], Config);
	        this.request = this.convertValues(source["request"], AnalysisRequest);
	        this.grid = this.convertValues(source["grid"], Grid);
	        this.aggregateScale = this.convertValues(source["aggregateScale"], Scale);
	        this.targetScales = this.convertValues(source["targetScales"], Scale);
	        this.searches = source["searches"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class ConfigSnapshot {
	    settings: Config;
	    revision: string;
	
	    static createFrom(source: any = {}) {
	        return new ConfigSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.settings = this.convertValues(source["settings"], Config);
	        this.revision = source["revision"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Diagnostic {
	    code: string;
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new Diagnostic(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.count = source["count"];
	    }
	}
	
	
	export class LayerPage {
	    offset: number;
	    total: number;
	    seconds: number[];
	    scores: number[];
	    reachable: boolean[];
	
	    static createFrom(source: any = {}) {
	        return new LayerPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.offset = source["offset"];
	        this.total = source["total"];
	        this.seconds = source["seconds"];
	        this.scores = source["scores"];
	        this.reachable = source["reachable"];
	    }
	}
	export class LayerRequest {
	    analysisId: string;
	    targetIndex: number;
	    scenario: string;
	    offset: number;
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new LayerRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.analysisId = source["analysisId"];
	        this.targetIndex = source["targetIndex"];
	        this.scenario = source["scenario"];
	        this.offset = source["offset"];
	        this.count = source["count"];
	    }
	}
	export class RouteService {
	    routeId: string;
	    name: LocalizedName;
	    mode: number;
	    directionIndex: number;
	
	    static createFrom(source: any = {}) {
	        return new RouteService(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.routeId = source["routeId"];
	        this.name = this.convertValues(source["name"], LocalizedName);
	        this.mode = source["mode"];
	        this.directionIndex = source["directionIndex"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LocalizedName {
	    ru: string;
	    kk: string;
	    en: string;
	
	    static createFrom(source: any = {}) {
	        return new LocalizedName(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ru = source["ru"];
	        this.kk = source["kk"];
	        this.en = source["en"];
	    }
	}
	export class Stop {
	    id: string;
	    name: LocalizedName;
	    point: Point;
	
	    static createFrom(source: any = {}) {
	        return new Stop(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = this.convertValues(source["name"], LocalizedName);
	        this.point = this.convertValues(source["point"], Point);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Leg {
	    kind: string;
	    fromStop?: Stop;
	    toStop?: Stop;
	    service?: RouteService;
	    seconds: number;
	    meters: number;
	    geometry: Point[];
	
	    static createFrom(source: any = {}) {
	        return new Leg(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.fromStop = this.convertValues(source["fromStop"], Stop);
	        this.toStop = this.convertValues(source["toStop"], Stop);
	        this.service = this.convertValues(source["service"], RouteService);
	        this.seconds = source["seconds"];
	        this.meters = source["meters"];
	        this.geometry = this.convertValues(source["geometry"], Point);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Limits {
	    maxCells: number;
	    maxAreaSquareMeters: number;
	    maxResults: number;
	    maxGraphEdges: number;
	    memoryBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new Limits(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.maxCells = source["maxCells"];
	        this.maxAreaSquareMeters = source["maxAreaSquareMeters"];
	        this.maxResults = source["maxResults"];
	        this.maxGraphEdges = source["maxGraphEdges"];
	        this.memoryBytes = source["memoryBytes"];
	    }
	}
	
	export class Metadata {
	    state: string;
	    error: string;
	    coverage?: Bounds;
	    stops: number;
	    routes: number;
	    directions: number;
	    visits: number;
	    diagnostics: Diagnostic[];
	    limits: Limits;
	
	    static createFrom(source: any = {}) {
	        return new Metadata(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.error = source["error"];
	        this.coverage = this.convertValues(source["coverage"], Bounds);
	        this.stops = source["stops"];
	        this.routes = source["routes"];
	        this.directions = source["directions"];
	        this.visits = source["visits"];
	        this.diagnostics = this.convertValues(source["diagnostics"], Diagnostic);
	        this.limits = this.convertValues(source["limits"], Limits);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Trip {
	    origin: Point;
	    target: Point;
	    reachable: boolean;
	    totalSeconds: number;
	    walkSeconds: number;
	    waitSeconds: number;
	    rideSeconds: number;
	    meters: number;
	    boardings: number;
	    transfers: number;
	    legs: Leg[];
	
	    static createFrom(source: any = {}) {
	        return new Trip(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.origin = this.convertValues(source["origin"], Point);
	        this.target = this.convertValues(source["target"], Point);
	        this.reachable = source["reachable"];
	        this.totalSeconds = source["totalSeconds"];
	        this.walkSeconds = source["walkSeconds"];
	        this.waitSeconds = source["waitSeconds"];
	        this.rideSeconds = source["rideSeconds"];
	        this.meters = source["meters"];
	        this.boardings = source["boardings"];
	        this.transfers = source["transfers"];
	        this.legs = this.convertValues(source["legs"], Leg);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RouteComparison {
	    target: Target;
	    optimistic: Trip;
	    pessimistic: Trip;
	
	    static createFrom(source: any = {}) {
	        return new RouteComparison(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.target = this.convertValues(source["target"], Target);
	        this.optimistic = this.convertValues(source["optimistic"], Trip);
	        this.pessimistic = this.convertValues(source["pessimistic"], Trip);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class RoutesRequest {
	    analysisId: string;
	    origin: Point;
	
	    static createFrom(source: any = {}) {
	        return new RoutesRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.analysisId = source["analysisId"];
	        this.origin = this.convertValues(source["origin"], Point);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	

}

