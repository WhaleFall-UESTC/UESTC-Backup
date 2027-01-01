export namespace backup {
	
	export class Filter {
	    include_dirs?: string[];
	    exclude_dirs?: string[];
	    include_files?: string[];
	    exclude_files?: string[];
	    include_paths?: string[];
	    exclude_paths?: string[];
	    min_bytes?: number;
	    max_bytes?: number;
	    modified_from?: string;
	    modified_to?: string;
	
	    static createFrom(source: any = {}) {
	        return new Filter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.include_dirs = source["include_dirs"];
	        this.exclude_dirs = source["exclude_dirs"];
	        this.include_files = source["include_files"];
	        this.exclude_files = source["exclude_files"];
	        this.include_paths = source["include_paths"];
	        this.exclude_paths = source["exclude_paths"];
	        this.min_bytes = source["min_bytes"];
	        this.max_bytes = source["max_bytes"];
	        this.modified_from = source["modified_from"];
	        this.modified_to = source["modified_to"];
	    }
	}

}

export namespace main {
	
	export class AppInfoReply {
	    code: number;
	    message?: string;
	    version: string;
	    os: string;
	    arch: string;
	    config_dir: string;
	    home_dir: string;
	
	    static createFrom(source: any = {}) {
	        return new AppInfoReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.version = source["version"];
	        this.os = source["os"];
	        this.arch = source["arch"];
	        this.config_dir = source["config_dir"];
	        this.home_dir = source["home_dir"];
	    }
	}
	export class ArchiveInfoReply {
	    code: number;
	    message?: string;
	    encrypted: boolean;
	    size: number;
	
	    static createFrom(source: any = {}) {
	        return new ArchiveInfoReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.encrypted = source["encrypted"];
	        this.size = source["size"];
	    }
	}
	export class ArchivePathReply {
	    code: number;
	    message?: string;
	    path: string;
	    dir: string;
	    file: string;
	
	    static createFrom(source: any = {}) {
	        return new ArchivePathReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.path = source["path"];
	        this.dir = source["dir"];
	        this.file = source["file"];
	    }
	}
	export class ArchiveRecord {
	    path: string;
	    kind: number;
	    size: number;
	    mod_time: string;
	
	    static createFrom(source: any = {}) {
	        return new ArchiveRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.size = source["size"];
	        this.mod_time = source["mod_time"];
	    }
	}
	export class FilterPreviewReply {
	    code: number;
	    message?: string;
	    paths: string[];
	    files: number;
	    bytes: number;
	    excluded: string[];
	    skips: manager.SkipInfo[];
	
	    static createFrom(source: any = {}) {
	        return new FilterPreviewReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.paths = source["paths"];
	        this.files = source["files"];
	        this.bytes = source["bytes"];
	        this.excluded = source["excluded"];
	        this.skips = this.convertValues(source["skips"], manager.SkipInfo);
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
	export class HistoryReply {
	    code: number;
	    message?: string;
	    history: manager.RunRecord[];
	
	    static createFrom(source: any = {}) {
	        return new HistoryReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.history = this.convertValues(source["history"], manager.RunRecord);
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
	export class JobReply {
	    code: number;
	    message?: string;
	    job_id?: string;
	
	    static createFrom(source: any = {}) {
	        return new JobReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.job_id = source["job_id"];
	    }
	}
	export class RecordsReply {
	    code: number;
	    message?: string;
	    records: ArchiveRecord[];
	
	    static createFrom(source: any = {}) {
	        return new RecordsReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.records = this.convertValues(source["records"], ArchiveRecord);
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
	export class RemoteReply {
	    code: number;
	    message?: string;
	    profile: manager.Profile;
	    targets: string[];
	
	    static createFrom(source: any = {}) {
	        return new RemoteReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.profile = this.convertValues(source["profile"], manager.Profile);
	        this.targets = source["targets"];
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
	export class Reply {
	    code: number;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new Reply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	    }
	}
	export class RepositoryDeleteReply {
	    code: number;
	    message?: string;
	    id?: string;
	    warning?: string;
	
	    static createFrom(source: any = {}) {
	        return new RepositoryDeleteReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.id = source["id"];
	        this.warning = source["warning"];
	    }
	}
	export class RepositoryReply {
	    code: number;
	    message?: string;
	    path: string;
	    versions: repository.VersionInfo[];
	
	    static createFrom(source: any = {}) {
	        return new RepositoryReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.path = source["path"];
	        this.versions = this.convertValues(source["versions"], repository.VersionInfo);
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
	export class SettingsReply {
	    code: number;
	    message?: string;
	    settings: manager.Settings;
	    tasks_path: string;
	    history_path: string;
	
	    static createFrom(source: any = {}) {
	        return new SettingsReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.settings = this.convertValues(source["settings"], manager.Settings);
	        this.tasks_path = source["tasks_path"];
	        this.history_path = source["history_path"];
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
	export class TasksReply {
	    code: number;
	    message?: string;
	    tasks: tasks.Task[];
	    locked_schedules: string[];
	    saved_schedules: string[];
	    can_save_schedule_credential: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TasksReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.tasks = this.convertValues(source["tasks"], tasks.Task);
	        this.locked_schedules = source["locked_schedules"];
	        this.saved_schedules = source["saved_schedules"];
	        this.can_save_schedule_credential = source["can_save_schedule_credential"];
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

export namespace manager {
	
	export class Profile {
	    username: string;
	    email: string;
	    phone: string;
	    avatar: string;
	
	    static createFrom(source: any = {}) {
	        return new Profile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.username = source["username"];
	        this.email = source["email"];
	        this.phone = source["phone"];
	        this.avatar = source["avatar"];
	    }
	}
	export class RepositoryRestoreOptions {
	    dst: string;
	    password: string;
	    conflict: number;
	    only: string[];
	
	    static createFrom(source: any = {}) {
	        return new RepositoryRestoreOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dst = source["dst"];
	        this.password = source["password"];
	        this.conflict = source["conflict"];
	        this.only = source["only"];
	    }
	}
	export class SkipInfo {
	    path: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new SkipInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.reason = source["reason"];
	    }
	}
	export class Result {
	    files: number;
	    renamed: number;
	    skipped: number;
	    bytes: number;
	    skips: SkipInfo[];
	    excluded?: string[];
	    unsupported: string[];
	    code: number;
	    message: string;
	    duration: number;
	    uploaded_blocks?: number;
	    uploaded_manifests?: number;
	    expired_versions?: number;
	    retention_warning?: string;
	    credential_warning?: string;
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = source["files"];
	        this.renamed = source["renamed"];
	        this.skipped = source["skipped"];
	        this.bytes = source["bytes"];
	        this.skips = this.convertValues(source["skips"], SkipInfo);
	        this.excluded = source["excluded"];
	        this.unsupported = source["unsupported"];
	        this.code = source["code"];
	        this.message = source["message"];
	        this.duration = source["duration"];
	        this.uploaded_blocks = source["uploaded_blocks"];
	        this.uploaded_manifests = source["uploaded_manifests"];
	        this.expired_versions = source["expired_versions"];
	        this.retention_warning = source["retention_warning"];
	        this.credential_warning = source["credential_warning"];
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
	export class RunRecord {
	    id: string;
	    time: number;
	    kind: string;
	    task_id?: string;
	    trigger?: string;
	    task?: string;
	    archive?: string;
	    state: string;
	    files: number;
	    bytes: number;
	    renamed: number;
	    skipped: number;
	    duration: number;
	    skips: SkipInfo[];
	    error?: string;
	    code: number;
	
	    static createFrom(source: any = {}) {
	        return new RunRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.time = source["time"];
	        this.kind = source["kind"];
	        this.task_id = source["task_id"];
	        this.trigger = source["trigger"];
	        this.task = source["task"];
	        this.archive = source["archive"];
	        this.state = source["state"];
	        this.files = source["files"];
	        this.bytes = source["bytes"];
	        this.renamed = source["renamed"];
	        this.skipped = source["skipped"];
	        this.duration = source["duration"];
	        this.skips = this.convertValues(source["skips"], SkipInfo);
	        this.error = source["error"];
	        this.code = source["code"];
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
	export class Settings {
	    default_algorithm: string;
	    restore_conflict: number;
	    start_with_windows: boolean;
	    minimize_to_tray: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.default_algorithm = source["default_algorithm"];
	        this.restore_conflict = source["restore_conflict"];
	        this.start_with_windows = source["start_with_windows"];
	        this.minimize_to_tray = source["minimize_to_tray"];
	    }
	}
	
	export class Snapshot {
	    id: string;
	    kind: string;
	    state: string;
	    task_id: string;
	    task: string;
	    phase: string;
	    path: string;
	    done_files: number;
	    total_files: number;
	    done_bytes: number;
	    total_bytes: number;
	    result?: Result;
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.state = source["state"];
	        this.task_id = source["task_id"];
	        this.task = source["task"];
	        this.phase = source["phase"];
	        this.path = source["path"];
	        this.done_files = source["done_files"];
	        this.total_files = source["total_files"];
	        this.done_bytes = source["done_bytes"];
	        this.total_bytes = source["total_bytes"];
	        this.result = this.convertValues(source["result"], Result);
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

export namespace repository {
	
	export class Retention {
	    mode: string;
	    value: number;
	
	    static createFrom(source: any = {}) {
	        return new Retention(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.value = source["value"];
	    }
	}
	export class VersionInfo {
	    id: string;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new VersionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.created_at = this.convertValues(source["created_at"], null);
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

export namespace tasks {
	
	export class Schedule {
	    interval: string;
	    next_run: number;
	
	    static createFrom(source: any = {}) {
	        return new Schedule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.interval = source["interval"];
	        this.next_run = source["next_run"];
	    }
	}
	export class Task {
	    id: string;
	    name: string;
	    source: string;
	    destination: string;
	    target_kind: string;
	    algorithm: string;
	    encrypted: boolean;
	    retention: repository.Retention;
	    filter?: backup.Filter;
	    schedule?: Schedule;
	    realtime?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Task(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.source = source["source"];
	        this.destination = source["destination"];
	        this.target_kind = source["target_kind"];
	        this.algorithm = source["algorithm"];
	        this.encrypted = source["encrypted"];
	        this.retention = this.convertValues(source["retention"], repository.Retention);
	        this.filter = this.convertValues(source["filter"], backup.Filter);
	        this.schedule = this.convertValues(source["schedule"], Schedule);
	        this.realtime = source["realtime"];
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

