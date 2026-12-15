export namespace ingest {
	
	export class Summary {
	    filesRead: number;
	    requestsAdded: number;
	    skipped: number;
	    errors: string[];
	
	    static createFrom(source: any = {}) {
	        return new Summary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.filesRead = source["filesRead"];
	        this.requestsAdded = source["requestsAdded"];
	        this.skipped = source["skipped"];
	        this.errors = source["errors"];
	    }
	}

}

export namespace store {
	
	export class DetailRow {
	    agent: string;
	    model: string;
	    effort: string;
	    cliVersion: string;
	    isSubagent: boolean;
	    requests: number;
	    sessions: number;
	    input: number;
	    output: number;
	    cacheWrite: number;
	    cacheRead: number;
	
	    static createFrom(source: any = {}) {
	        return new DetailRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agent = source["agent"];
	        this.model = source["model"];
	        this.effort = source["effort"];
	        this.cliVersion = source["cliVersion"];
	        this.isSubagent = source["isSubagent"];
	        this.requests = source["requests"];
	        this.sessions = source["sessions"];
	        this.input = source["input"];
	        this.output = source["output"];
	        this.cacheWrite = source["cacheWrite"];
	        this.cacheRead = source["cacheRead"];
	    }
	}
	export class Filter {
	    from: string;
	    to: string;
	    sources: string[];
	    models: string[];
	    efforts: string[];
	    cliVersions: string[];
	    agents: string[];
	    tools: string[];
	
	    static createFrom(source: any = {}) {
	        return new Filter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	        this.sources = source["sources"];
	        this.models = source["models"];
	        this.efforts = source["efforts"];
	        this.cliVersions = source["cliVersions"];
	        this.agents = source["agents"];
	        this.tools = source["tools"];
	    }
	}
	export class Measures {
	    requests: number;
	    sessions: number;
	    input: number;
	    output: number;
	    cacheWrite: number;
	    cacheRead: number;
	
	    static createFrom(source: any = {}) {
	        return new Measures(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requests = source["requests"];
	        this.sessions = source["sessions"];
	        this.input = source["input"];
	        this.output = source["output"];
	        this.cacheWrite = source["cacheWrite"];
	        this.cacheRead = source["cacheRead"];
	    }
	}
	export class Row {
	    key: string;
	    requests: number;
	    sessions: number;
	    input: number;
	    output: number;
	    cacheWrite: number;
	    cacheRead: number;
	
	    static createFrom(source: any = {}) {
	        return new Row(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.requests = source["requests"];
	        this.sessions = source["sessions"];
	        this.input = source["input"];
	        this.output = source["output"];
	        this.cacheWrite = source["cacheWrite"];
	        this.cacheRead = source["cacheRead"];
	    }
	}
	export class ToolRow {
	    key: string;
	    calls: number;
	    sessions: number;
	
	    static createFrom(source: any = {}) {
	        return new ToolRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.calls = source["calls"];
	        this.sessions = source["sessions"];
	    }
	}
	export class SessionDetail {
	    self: Measures;
	    withSubagents: Measures;
	    rows: DetailRow[];
	    tools: ToolRow[];
	
	    static createFrom(source: any = {}) {
	        return new SessionDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.self = this.convertValues(source["self"], Measures);
	        this.withSubagents = this.convertValues(source["withSubagents"], Measures);
	        this.rows = this.convertValues(source["rows"], DetailRow);
	        this.tools = this.convertValues(source["tools"], ToolRow);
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
	export class SessionRow {
	    id: string;
	    source: string;
	    project: string;
	    title: string;
	    first: number;
	    last: number;
	    subagentRequests: number;
	    requests: number;
	    sessions: number;
	    input: number;
	    output: number;
	    cacheWrite: number;
	    cacheRead: number;
	
	    static createFrom(source: any = {}) {
	        return new SessionRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.source = source["source"];
	        this.project = source["project"];
	        this.title = source["title"];
	        this.first = source["first"];
	        this.last = source["last"];
	        this.subagentRequests = source["subagentRequests"];
	        this.requests = source["requests"];
	        this.sessions = source["sessions"];
	        this.input = source["input"];
	        this.output = source["output"];
	        this.cacheWrite = source["cacheWrite"];
	        this.cacheRead = source["cacheRead"];
	    }
	}

}

