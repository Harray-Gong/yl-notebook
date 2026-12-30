export namespace main {
	
	export class AuthView {
	    needed: boolean;
	    userCode: string;
	    url: string;
	
	    static createFrom(source: any = {}) {
	        return new AuthView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.needed = source["needed"];
	        this.userCode = source["userCode"];
	        this.url = source["url"];
	    }
	}
	export class ConnectRequest {
	    provider: string;
	    path: string;
	    clientId: string;
	    client: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnectRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.path = source["path"];
	        this.clientId = source["clientId"];
	        this.client = source["client"];
	    }
	}
	export class Detail {
	    id: string;
	    title: string;
	    snippet: string;
	    notebook: string;
	    tags: string[];
	    pinned: boolean;
	    trashed: boolean;
	    conflict: boolean;
	    template: boolean;
	    file: boolean;
	    createdAt: string;
	    updatedAt: string;
	    body: string;
	    rev: number;
	
	    static createFrom(source: any = {}) {
	        return new Detail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.snippet = source["snippet"];
	        this.notebook = source["notebook"];
	        this.tags = source["tags"];
	        this.pinned = source["pinned"];
	        this.trashed = source["trashed"];
	        this.conflict = source["conflict"];
	        this.template = source["template"];
	        this.file = source["file"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.body = source["body"];
	        this.rev = source["rev"];
	    }
	}
	export class HistoryItem {
	    stamp: number;
	    title: string;
	    body: string;
	
	    static createFrom(source: any = {}) {
	        return new HistoryItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.stamp = source["stamp"];
	        this.title = source["title"];
	        this.body = source["body"];
	    }
	}
	export class RemoteView {
	    id: string;
	    provider: string;
	    client: string;
	    path: string;
	    lastSync: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new RemoteView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.provider = source["provider"];
	        this.client = source["client"];
	        this.path = source["path"];
	        this.lastSync = source["lastSync"];
	        this.error = source["error"];
	    }
	}
	export class SaveResult {
	    note: Detail;
	    conflict: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SaveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.note = this.convertValues(source["note"], Detail);
	        this.conflict = source["conflict"];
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
	export class Status {
	    ready: boolean;
	    dir: string;
	    default: string;
	    error: string;
	    platform: string;
	    problems: string[];
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ready = source["ready"];
	        this.dir = source["dir"];
	        this.default = source["default"];
	        this.error = source["error"];
	        this.platform = source["platform"];
	        this.problems = source["problems"];
	    }
	}
	export class Summary {
	    id: string;
	    title: string;
	    snippet: string;
	    notebook: string;
	    tags: string[];
	    pinned: boolean;
	    trashed: boolean;
	    conflict: boolean;
	    template: boolean;
	    file: boolean;
	    createdAt: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Summary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.snippet = source["snippet"];
	        this.notebook = source["notebook"];
	        this.tags = source["tags"];
	        this.pinned = source["pinned"];
	        this.trashed = source["trashed"];
	        this.conflict = source["conflict"];
	        this.template = source["template"];
	        this.file = source["file"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class SyncStatus {
	    running: boolean;
	    error: string;
	    hold: string;
	    result: sync.Result;
	    time: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.running = source["running"];
	        this.error = source["error"];
	        this.hold = source["hold"];
	        this.result = this.convertValues(source["result"], sync.Result);
	        this.time = source["time"];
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

export namespace sync {
	
	export class Diff {
	    path: string;
	    kind: string;
	
	    static createFrom(source: any = {}) {
	        return new Diff(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.kind = source["kind"];
	    }
	}
	export class Result {
	    pulled: number;
	    pushed: number;
	    conflicts: number;
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pulled = source["pulled"];
	        this.pushed = source["pushed"];
	        this.conflicts = source["conflicts"];
	    }
	}

}

export namespace vault {
	
	export class Edit {
	    title: string;
	    body: string;
	    notebook: string;
	    tags: string[];
	    pinned: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Edit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.body = source["body"];
	        this.notebook = source["notebook"];
	        this.tags = source["tags"];
	        this.pinned = source["pinned"];
	    }
	}
	export class Settings {
	    sync_minutes: number;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sync_minutes = source["sync_minutes"];
	    }
	}
	export class Template {
	    id: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new Template(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	    }
	}

}

