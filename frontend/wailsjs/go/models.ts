export namespace core {
	
	export class BackupFileInfo {
	    vmName: string;
	    fileName: string;
	    filePath: string;
	    size: number;
	    date: string;
	
	    static createFrom(source: any = {}) {
	        return new BackupFileInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vmName = source["vmName"];
	        this.fileName = source["fileName"];
	        this.filePath = source["filePath"];
	        this.size = source["size"];
	        this.date = source["date"];
	    }
	}
	export class DiskInfo {
	    drive: string;
	    label: string;
	    totalGB: number;
	    freeGB: number;
	    usedGB: number;
	    usePct: number;
	
	    static createFrom(source: any = {}) {
	        return new DiskInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.drive = source["drive"];
	        this.label = source["label"];
	        this.totalGB = source["totalGB"];
	        this.freeGB = source["freeGB"];
	        this.usedGB = source["usedGB"];
	        this.usePct = source["usePct"];
	    }
	}
	export class HealthStatus {
	    name: string;
	    status: string;
	    message: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new HealthStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.status = source["status"];
	        this.message = source["message"];
	        this.value = source["value"];
	    }
	}
	export class HealthReport {
	    timestamp: string;
	    overall: string;
	    checks: HealthStatus[];
	
	    static createFrom(source: any = {}) {
	        return new HealthReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.timestamp = source["timestamp"];
	        this.overall = source["overall"];
	        this.checks = this.convertValues(source["checks"], HealthStatus);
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
	
	export class NetAdapter {
	    name: string;
	    status: string;
	    speed: string;
	    macAddress: string;
	    ipAddress: string;
	
	    static createFrom(source: any = {}) {
	        return new NetAdapter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.status = source["status"];
	        this.speed = source["speed"];
	        this.macAddress = source["macAddress"];
	        this.ipAddress = source["ipAddress"];
	    }
	}
	export class HostInfo {
	    computerName: string;
	    osName: string;
	    osVersion: string;
	    cpuModel: string;
	    cpuCores: number;
	    cpuThreads: number;
	    cpuUsage: number;
	    totalRAM: number;
	    freeRAM: number;
	    usedRAM: number;
	    ramUsePct: number;
	    uptime: string;
	    uptimeSeconds: number;
	    disks: DiskInfo[];
	    netAdapters: NetAdapter[];
	    vmCount: number;
	    vmRunning: number;
	
	    static createFrom(source: any = {}) {
	        return new HostInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.computerName = source["computerName"];
	        this.osName = source["osName"];
	        this.osVersion = source["osVersion"];
	        this.cpuModel = source["cpuModel"];
	        this.cpuCores = source["cpuCores"];
	        this.cpuThreads = source["cpuThreads"];
	        this.cpuUsage = source["cpuUsage"];
	        this.totalRAM = source["totalRAM"];
	        this.freeRAM = source["freeRAM"];
	        this.usedRAM = source["usedRAM"];
	        this.ramUsePct = source["ramUsePct"];
	        this.uptime = source["uptime"];
	        this.uptimeSeconds = source["uptimeSeconds"];
	        this.disks = this.convertValues(source["disks"], DiskInfo);
	        this.netAdapters = this.convertValues(source["netAdapters"], NetAdapter);
	        this.vmCount = source["vmCount"];
	        this.vmRunning = source["vmRunning"];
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
	
	export class VM {
	    name: string;
	    state: string;
	    status: string;
	    cpuUsage: number;
	    memoryAssigned: number;
	
	    static createFrom(source: any = {}) {
	        return new VM(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.state = source["state"];
	        this.status = source["status"];
	        this.cpuUsage = source["cpuUsage"];
	        this.memoryAssigned = source["memoryAssigned"];
	    }
	}
	export class VMDetail {
	    name: string;
	    state: string;
	    status: string;
	    cpuUsage: number;
	    memoryAssigned: number;
	    uptime: string;
	    generation: number;
	    version: string;
	    path: string;
	    snapshots: string[];
	    networkAdapters: string[];
	    hardDrives: string[];
	
	    static createFrom(source: any = {}) {
	        return new VMDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.state = source["state"];
	        this.status = source["status"];
	        this.cpuUsage = source["cpuUsage"];
	        this.memoryAssigned = source["memoryAssigned"];
	        this.uptime = source["uptime"];
	        this.generation = source["generation"];
	        this.version = source["version"];
	        this.path = source["path"];
	        this.snapshots = source["snapshots"];
	        this.networkAdapters = source["networkAdapters"];
	        this.hardDrives = source["hardDrives"];
	    }
	}

}

export namespace main {
	
	export class ServiceInfo {
	    name: string;
	    displayName: string;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new ServiceInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.displayName = source["displayName"];
	        this.status = source["status"];
	    }
	}

}

export namespace storage {
	
	export class OperationLog {
	    ID: number;
	    Type: string;
	    TargetVM: string;
	    Status: string;
	    Message: string;
	    // Go type: time
	    Timestamp: any;
	
	    static createFrom(source: any = {}) {
	        return new OperationLog(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.Type = source["Type"];
	        this.TargetVM = source["TargetVM"];
	        this.Status = source["Status"];
	        this.Message = source["Message"];
	        this.Timestamp = this.convertValues(source["Timestamp"], null);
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
	export class Schedule {
	    ID: number;
	    CronString: string;
	    VMList: string;
	    Destination: string;
	    Enabled: boolean;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new Schedule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CronString = source["CronString"];
	        this.VMList = source["VMList"];
	        this.Destination = source["Destination"];
	        this.Enabled = source["Enabled"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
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
	    ID: number;
	    Mode: string;
	    ApiKey: string;
	    ServerPort: string;
	    Theme: string;
	    RetentionCount: number;
	    Archiver: string;
	    CompressionLevel: number;
	    TelegramBotToken: string;
	    TelegramChatID: string;
	    TelegramEnabled: boolean;
	    TelegramOnlyErrors: boolean;
	    LogRetentionCount: number;
	    S3Enabled: boolean;
	    S3Endpoint: string;
	    S3Region: string;
	    S3Bucket: string;
	    S3AccessKey: string;
	    S3SecretKey: string;
	    S3Prefix: string;
	    S3RetentionCount: number;
	    BackupPath: string;
	    SMBEnabled: boolean;
	    SMBPath: string;
	    SMBUser: string;
	    SMBPassword: string;
	    WebDAVEnabled: boolean;
	    WebDAVURL: string;
	    WebDAVUser: string;
	    WebDAVPassword: string;
	    WebDAVPath: string;
	    SwaggerEnabled: boolean;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.Mode = source["Mode"];
	        this.ApiKey = source["ApiKey"];
	        this.ServerPort = source["ServerPort"];
	        this.Theme = source["Theme"];
	        this.RetentionCount = source["RetentionCount"];
	        this.Archiver = source["Archiver"];
	        this.CompressionLevel = source["CompressionLevel"];
	        this.TelegramBotToken = source["TelegramBotToken"];
	        this.TelegramChatID = source["TelegramChatID"];
	        this.TelegramEnabled = source["TelegramEnabled"];
	        this.TelegramOnlyErrors = source["TelegramOnlyErrors"];
	        this.LogRetentionCount = source["LogRetentionCount"];
	        this.S3Enabled = source["S3Enabled"];
	        this.S3Endpoint = source["S3Endpoint"];
	        this.S3Region = source["S3Region"];
	        this.S3Bucket = source["S3Bucket"];
	        this.S3AccessKey = source["S3AccessKey"];
	        this.S3SecretKey = source["S3SecretKey"];
	        this.S3Prefix = source["S3Prefix"];
	        this.S3RetentionCount = source["S3RetentionCount"];
	        this.BackupPath = source["BackupPath"];
	        this.SMBEnabled = source["SMBEnabled"];
	        this.SMBPath = source["SMBPath"];
	        this.SMBUser = source["SMBUser"];
	        this.SMBPassword = source["SMBPassword"];
	        this.WebDAVEnabled = source["WebDAVEnabled"];
	        this.WebDAVURL = source["WebDAVURL"];
	        this.WebDAVUser = source["WebDAVUser"];
	        this.WebDAVPassword = source["WebDAVPassword"];
	        this.WebDAVPath = source["WebDAVPath"];
	        this.SwaggerEnabled = source["SwaggerEnabled"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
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

