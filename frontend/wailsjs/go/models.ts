export namespace config {
	
	export class CacheConfig {
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new CacheConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	    }
	}
	export class Settings {
	    ignoreGlobs: string[];
	    readingPaceLinesPerHour: number;
	    refreshIntervalMinutes: number;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ignoreGlobs = source["ignoreGlobs"];
	        this.readingPaceLinesPerHour = source["readingPaceLinesPerHour"];
	        this.refreshIntervalMinutes = source["refreshIntervalMinutes"];
	    }
	}
	export class RepoSettings {
	    ignoreGlobs: string[];
	
	    static createFrom(source: any = {}) {
	        return new RepoSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ignoreGlobs = source["ignoreGlobs"];
	    }
	}
	export class Dashboard {
	    id: string;
	    name: string;
	    mode: domain.DashboardMode;
	    repos: domain.RepoRef[];
	    defaultFilter: domain.Filter;
	    showDrafts: boolean;
	    excludedAuthors: string[];
	
	    static createFrom(source: any = {}) {
	        return new Dashboard(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.mode = source["mode"];
	        this.repos = this.convertValues(source["repos"], domain.RepoRef);
	        this.defaultFilter = source["defaultFilter"];
	        this.showDrafts = source["showDrafts"];
	        this.excludedAuthors = source["excludedAuthors"];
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
	    dashboards: Dashboard[];
	    repos: Record<string, RepoSettings>;
	    settings: Settings;
	    cache: CacheConfig;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dashboards = this.convertValues(source["dashboards"], Dashboard);
	        this.repos = this.convertValues(source["repos"], RepoSettings, true);
	        this.settings = this.convertValues(source["settings"], Settings);
	        this.cache = this.convertValues(source["cache"], CacheConfig);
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

export namespace domain {
	
	export enum AccountProblemKind {
	    CLIFailed = "cli_failed",
	    CLINotInstalled = "cli_not_installed",
	    NotLoggedIn = "not_logged_in",
	}
	export enum CIState {
	    Failing = "failing",
	    None = "none",
	    Passing = "passing",
	    Pending = "pending",
	}
	export enum DashboardMode {
	    MyPRs = "my_prs",
	    Reviewing = "reviewing",
	}
	export enum Filter {
	    AllOpen = "all_open",
	    NeedsMyReview = "needs_my_review",
	    NotMine = "not_mine",
	}
	export enum MergeState {
	    Clean = "clean",
	    Conflicts = "conflicts",
	    Unknown = "unknown",
	}
	export enum ProviderKind {
	    GitHub = "github",
	    GitLab = "gitlab",
	}
	export enum ReviewerState {
	    Approved = "approved",
	    ChangesRequested = "changes_requested",
	    Commented = "commented",
	    Pending = "pending",
	}
	export enum Sort {
	    NeedsMyAction = "needs_my_action",
	    QuickWins = "quick_wins",
	    WaitingLongest = "waiting_longest",
	}
	export class Account {
	    provider: ProviderKind;
	    host: string;
	    login: string;
	    active: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Account(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.host = source["host"];
	        this.login = source["login"];
	        this.active = source["active"];
	    }
	}
	export class AccountProblem {
	    provider: ProviderKind;
	    host: string;
	    kind: AccountProblemKind;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new AccountProblem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.host = source["host"];
	        this.kind = source["kind"];
	        this.message = source["message"];
	    }
	}
	export class AccountDiscovery {
	    accounts: Account[];
	    problems: AccountProblem[];
	
	    static createFrom(source: any = {}) {
	        return new AccountDiscovery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.accounts = this.convertValues(source["accounts"], Account);
	        this.problems = this.convertValues(source["problems"], AccountProblem);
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
	
	export class RepoRef {
	    provider: ProviderKind;
	    host: string;
	    account: string;
	    fullPath: string;
	
	    static createFrom(source: any = {}) {
	        return new RepoRef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.host = source["host"];
	        this.account = source["account"];
	        this.fullPath = source["fullPath"];
	    }
	}

}

export namespace main {
	
	export class ConfigInfo {
	    config: config.Config;
	    path: string;
	    cachePath: string;
	
	    static createFrom(source: any = {}) {
	        return new ConfigInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.config = this.convertValues(source["config"], config.Config);
	        this.path = source["path"];
	        this.cachePath = source["cachePath"];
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
	export class RestoreResult {
	    config: config.Config;
	    path: string;
	    cachePath: string;
	    added: number;
	
	    static createFrom(source: any = {}) {
	        return new RestoreResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.config = this.convertValues(source["config"], config.Config);
	        this.path = source["path"];
	        this.cachePath = source["cachePath"];
	        this.added = source["added"];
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

