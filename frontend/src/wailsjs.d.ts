export { };

declare global {
    interface Window {
        go: {
            main: {
                App: {
                    GetVMs: () => Promise<VM[]>;
                    StartVM: (vmName: string) => Promise<void>;
                    StopVM: (vmName: string) => Promise<void>;
                    RestartVM: (vmName: string) => Promise<void>;
                };
            };
        };
    }
}

export interface VM {
    name: string;
    state: string;
    status: string;
    cpuUsage: number;
    memoryAssigned: number;
}
