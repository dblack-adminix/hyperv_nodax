import { useEffect, useState } from 'react';
import './App.css';
import { GetVMs, StartVM, StopVM, RestartVM, GetSettings, BackupNow, GetVMDetail, GetHostInfo, DeployVM, RenameVM, CreateSnapshot, GetServiceStatus, StartServiceCmd, StopServiceCmd, RestartServiceCmd, ListBackups, RestoreVM, BrowseDirectory, GetHealthReport, DeleteVM } from '../wailsjs/go/main/App';
import { core, storage } from '../wailsjs/go/models';

import { ActivityLog } from './components/ActivityLog';
import { Settings } from './components/Settings';
import logoImg from './assets/logo.png';

type Tab = 'dashboard' | 'backups' | 'logs' | 'settings';
type StateFilter = 'all' | 'running' | 'stopped';

// --- localStorage cache helpers ---
const CACHE_KEYS = {
    vms: 'nodax_cache_vms',
    hostInfo: 'nodax_cache_hostInfo',
    settings: 'nodax_cache_settings',
    serviceStatus: 'nodax_cache_serviceStatus',
    healthReport: 'nodax_cache_healthReport',
};

function cacheSet(key: string, data: any) {
    try { localStorage.setItem(key, JSON.stringify(data)); } catch {}
}

function cacheGet<T>(key: string): T | null {
    try {
        const raw = localStorage.getItem(key);
        return raw ? JSON.parse(raw) as T : null;
    } catch { return null; }
}

function App() {
    const [activeTab, setActiveTab] = useState<Tab>('dashboard');
    const [vms, setVms] = useState<core.VM[]>(() => cacheGet<core.VM[]>(CACHE_KEYS.vms) || []);
    const [hostInfo, setHostInfo] = useState<core.HostInfo | null>(() => cacheGet<core.HostInfo>(CACHE_KEYS.hostInfo));
    const [error, setError] = useState<string | null>(null);
    const [filter, setFilter] = useState('');
    const [stateFilter, setStateFilter] = useState<StateFilter>('all');
    const [showFilterDropdown, setShowFilterDropdown] = useState(false);
    const [actionLoading, setActionLoading] = useState<string | null>(null);
    const [settings, setSettings] = useState<storage.Settings | null>(() => cacheGet<storage.Settings>(CACHE_KEYS.settings));
    const [vmLoading, setVmLoading] = useState(() => !cacheGet(CACHE_KEYS.vms));
    const [serviceStatus, setServiceStatus] = useState<string>(() => cacheGet<string>(CACHE_KEYS.serviceStatus) || '...');
    const [serviceLoading, setServiceLoading] = useState(false);

    // Backup modal
    const [backupModal, setBackupModal] = useState<string | null>(null);
    const [backupDest, setBackupDest] = useState('D:\\Backups');
    const [backupStatus, setBackupStatus] = useState<string | null>(null);

    // VM Detail modal
    const [detailVM, setDetailVM] = useState<core.VMDetail | null>(null);
    const [detailLoading, setDetailLoading] = useState(false);

    // Rename modal
    const [renameModal, setRenameModal] = useState<string | null>(null);
    const [newName, setNewName] = useState('');

    // Snapshot modal
    const [snapshotModal, setSnapshotModal] = useState<string | null>(null);
    const [snapshotName, setSnapshotName] = useState('');

    // Deploy VM modal
    const [showDeployModal, setShowDeployModal] = useState(false);
    const [deployForm, setDeployForm] = useState({
        name: '',
        cpu: 2,
        ram: 4,
        storagePath: 'D:\\Hyper-V',
        switch: 'Default Switch',
        osType: 'windows'
    });
    const [deployDisks, setDeployDisks] = useState<number[]>([127]);
    const [deployLoading, setDeployLoading] = useState(false);

    // Restore state
    const [backupsList, setBackupsList] = useState<core.BackupFileInfo[]>([]);
    const [backupsLoading, setBackupsLoading] = useState(false);
    const [backupScanDir, setBackupScanDir] = useState('D:\\Backups');
    const [restoreModal, setRestoreModal] = useState<core.BackupFileInfo | null>(null);
    const [restoreNewName, setRestoreNewName] = useState('');
    const [restorePath, setRestorePath] = useState('');
    const [restoreStatus, setRestoreStatus] = useState<string | null>(null);

    // Health checks
    const [healthReport, setHealthReport] = useState<core.HealthReport | null>(() => cacheGet<core.HealthReport>(CACHE_KEYS.healthReport));
    const [healthLoading, setHealthLoading] = useState(false);

    const fetchVMs = async () => {
        try {
            setError(null);
            const vmList = await GetVMs();
            const list = vmList || [];
            setVms(list);
            cacheSet(CACHE_KEYS.vms, list);
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Ошибка загрузки');
        } finally {
            setVmLoading(false);
        }
    };

    const fetchHostInfo = async () => {
        try {
            const info = await GetHostInfo();
            setHostInfo(info);
            cacheSet(CACHE_KEYS.hostInfo, info);
        } catch (err) {
            console.error('Host info fail:', err);
        }
    };

    const fetchSettings = async () => {
        try {
            const s = await GetSettings();
            setSettings(s);
            cacheSet(CACHE_KEYS.settings, s);
            if (s.BackupPath) {
                setBackupScanDir(s.BackupPath);
            }
        } catch (err) {
            console.error('Settings load fail:', err);
        }
    };

    const fetchServiceStatus = async () => {
        try {
            const s = await GetServiceStatus();
            setServiceStatus(s.status);
            cacheSet(CACHE_KEYS.serviceStatus, s.status);
        } catch { setServiceStatus('Unknown'); }
    };

    const handleServiceAction = async (action: 'start' | 'stop' | 'restart') => {
        setServiceLoading(true);
        try {
            if (action === 'start') await StartServiceCmd();
            else if (action === 'stop') await StopServiceCmd();
            else await RestartServiceCmd();
            await new Promise(r => setTimeout(r, 2000));
            await fetchServiceStatus();
        } catch (err: any) {
            setError(err?.message || 'Ошибка управления службой');
        } finally {
            setServiceLoading(false);
        }
    };

    const fetchHealth = async () => {
        try {
            setHealthLoading(true);
            const report = await GetHealthReport();
            setHealthReport(report);
            cacheSet(CACHE_KEYS.healthReport, report);
        } catch {} finally {
            setHealthLoading(false);
        }
    };

    useEffect(() => {
        fetchVMs();
        fetchHostInfo();
        fetchSettings();
        fetchServiceStatus();
        fetchHealth();
        const vmInterval = setInterval(fetchVMs, 3000);
        const hostInterval = setInterval(fetchHostInfo, 10000);
        const svcInterval = setInterval(fetchServiceStatus, 5000);
        const healthInterval = setInterval(fetchHealth, 30000);
        return () => { clearInterval(vmInterval); clearInterval(hostInterval); clearInterval(svcInterval); clearInterval(healthInterval); };
    }, []);

    // Auto-scan backups when switching to backups tab
    useEffect(() => {
        if (activeTab === 'backups' && backupScanDir) {
            fetchBackups();
        }
    }, [activeTab]);


    const handleAction = async (action: 'start' | 'stop' | 'restart', vmName: string) => {
        try {
            setActionLoading(vmName);
            if (action === 'start') await StartVM(vmName);
            else if (action === 'stop') await StopVM(vmName);
            else await RestartVM(vmName);
            await fetchVMs();
        } catch (err) {
            setError(err instanceof Error ? err.message : `Ошибка: ${action}`);
        } finally {
            setActionLoading(null);
        }
    };

    const handleBackupOpen = (vmName: string) => {
        setBackupModal(vmName);
        setBackupStatus(null);
    };

    const handleBackupStart = async () => {
        if (!backupModal) return;
        try {
            setBackupStatus('starting');
            await BackupNow(backupModal, backupDest);
            setBackupStatus('started');
        } catch (err) {
            setBackupStatus('error: ' + (err instanceof Error ? err.message : String(err)));
        }
    };

    const handleDetailOpen = async (vmName: string) => {
        try {
            setDetailLoading(true);
            const detail = await GetVMDetail(vmName);
            setDetailVM(detail);
        } catch (err) {
            setError('Ошибка загрузки деталей: ' + (err instanceof Error ? err.message : String(err)));
        } finally {
            setDetailLoading(false);
        }
    };

    const handleRenameOpen = (vmName: string) => {
        setRenameModal(vmName);
        setNewName(vmName);
    };

    const handleRenameStart = async () => {
        if (!renameModal || !newName) return;
        try {
            await RenameVM(renameModal, newName);
            setRenameModal(null);
            fetchVMs();
        } catch (err) {
            alert('Ошибка переименования: ' + (err instanceof Error ? err.message : String(err)));
        }
    };

    const handleSnapshotOpen = (vmName: string) => {
        setSnapshotModal(vmName);
        const timestamp = new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19);
        setSnapshotName(`Snapshot-${timestamp}`);
    };

    const handleSnapshotStart = async () => {
        if (!snapshotModal || !snapshotName) return;
        try {
            await CreateSnapshot(snapshotModal, snapshotName);
            setSnapshotModal(null);
            alert(`Снимок создан для ${snapshotModal}`);
        } catch (err) {
            alert('Ошибка создания снимка: ' + (err instanceof Error ? err.message : String(err)));
        }
    };

    const handleDeployStart = async () => {
        if (!deployForm.name || !deployForm.storagePath) {
            alert('Заполните имя и папку хранения');
            return;
        }
        try {
            setDeployLoading(true);
            await DeployVM(deployForm.name, deployForm.cpu, deployForm.ram, deployForm.storagePath, deployForm.switch, JSON.stringify(deployDisks), deployForm.osType);
            setShowDeployModal(false);
            alert(`ВМ ${deployForm.name} успешно создана!`);
            fetchVMs();
        } catch (err) {
            alert('Ошибка создания: ' + (err instanceof Error ? err.message : String(err)));
        } finally {
            setDeployLoading(false);
        }
    };

    const fetchBackups = async () => {
        try {
            setBackupsLoading(true);
            const list = await ListBackups(backupScanDir);
            setBackupsList(list || []);
        } catch (err) {
            console.error('Failed to load backups:', err);
            setBackupsList([]);
        } finally {
            setBackupsLoading(false);
        }
    };

    const handleRestoreOpen = (backup: core.BackupFileInfo) => {
        setRestoreModal(backup);
        setRestoreNewName('');
        setRestorePath('');
        setRestoreStatus(null);
    };

    const handleRestoreStart = async () => {
        if (!restoreModal) return;
        try {
            setRestoreStatus('starting');
            await RestoreVM(restoreModal.filePath, restoreNewName, restorePath);
            setRestoreStatus('started');
        } catch (err) {
            setRestoreStatus('error: ' + (err instanceof Error ? err.message : String(err)));
        }
    };

    const formatFileSize = (bytes: number) => {
        if (bytes >= 1024 * 1024 * 1024) return (bytes / (1024 * 1024 * 1024)).toFixed(2) + ' GB';
        if (bytes >= 1024 * 1024) return (bytes / (1024 * 1024)).toFixed(0) + ' MB';
        return (bytes / 1024).toFixed(0) + ' KB';
    };

    const isRunning = (state: string) => state === 'Running' || state === '2';
    const isStopped = (state: string) => state === 'Off' || state === '3';

    const filteredVMs = vms.filter(vm => {
        const matchesName = vm.name.toLowerCase().includes(filter.toLowerCase());
        const matchesState =
            stateFilter === 'all' ||
            (stateFilter === 'running' && isRunning(vm.state)) ||
            (stateFilter === 'stopped' && isStopped(vm.state));
        return matchesName && matchesState;
    });

    const runningCount = vms.filter(vm => isRunning(vm.state)).length;
    const stoppedCount = vms.filter(vm => isStopped(vm.state)).length;
    const totalVMs = vms.length;
    const runningPct = totalVMs > 0 ? (runningCount / totalVMs) * 100 : 0;
    const avgVmCpu = totalVMs > 0
        ? vms.reduce((sum, vm) => sum + (Number(vm.cpuUsage) || 0), 0) / totalVMs
        : 0;
    const totalAssignedMem = vms.reduce((sum, vm) => sum + (Number(vm.memoryAssigned) || 0), 0);
    const topCpuVm = totalVMs > 0
        ? vms.reduce((top, vm) => ((Number(vm.cpuUsage) || 0) > (Number(top.cpuUsage) || 0) ? vm : top), vms[0])
        : null;
    const topRamVm = totalVMs > 0
        ? vms.reduce((top, vm) => ((Number(vm.memoryAssigned) || 0) > (Number(top.memoryAssigned) || 0) ? vm : top), vms[0])
        : null;
    const diskAgg = (hostInfo?.disks || []).reduce((acc: { total: number; used: number; free: number }, d: any) => {
        const total = Number(d.totalGB) || 0;
        const used = Number(d.usedGB) || Math.max(total - (Number(d.freeGB) || 0), 0);
        const free = Math.max(total - used, 0);
        acc.total += total;
        acc.used += used;
        acc.free += free;
        return acc;
    }, { total: 0, used: 0, free: 0 });
    const diskUsedPct = diskAgg.total > 0 ? (diskAgg.used / diskAgg.total) * 100 : 0;
    const healthChecks = healthReport?.checks || [];
    const healthOk = healthChecks.filter(c => c.status === 'ok').length;
    const healthWarn = healthChecks.filter(c => c.status === 'warning').length;
    const healthErr = healthChecks.filter(c => c.status === 'error').length;

    const formatMemory = (bytes: number) => {
        const gb = bytes / (1024 * 1024 * 1024);
        return gb >= 0.1 ? `${gb.toFixed(1)} GB` : `${(bytes / (1024 * 1024)).toFixed(0)} MB`;
    };

    return (
        <div className="app-container">
            <div className="app-bg-gradient"></div>
            {/* Header - Compact Desktop */}
            <header className="main-header">
                <div className="header-left">
                    <div className="header-title">
                        <img src={logoImg} alt="NODAX PRO" className="header-logo" />
                        <span className="header-system-label">
                            <span className="label-gradient">HYPER-V</span> BACKUP & <span className="label-gradient">MANAGEMENT</span> SYSTEM
                        </span>
                    </div>
                    <div className="system-status">
                        <div className="status-online">{hostInfo?.computerName || 'Подключение...'}</div>
                        <div className="api-status-badge" title={hostInfo?.osName}>
                            <div className="api-status-dot"></div>
                            <span className="api-status-text">Port: {settings?.ServerPort || '9000'}</span>
                        </div>
                    </div>
                </div>
                <div className="header-actions">
                    <div className={`svc-badge ${serviceStatus === 'Running' ? 'svc-running' : serviceStatus === 'Stopped' ? 'svc-stopped' : 'svc-unknown'}`}>
                        <span className="svc-dot"></span>
                        <span className="svc-label">Служба: {serviceStatus === 'Running' ? 'Работает' : serviceStatus === 'Stopped' ? 'Остановлена' : serviceStatus === 'NotInstalled' ? 'Не установлена' : serviceStatus}</span>
                        {serviceStatus === 'Running' && (
                            <>
                                <button className="svc-btn svc-btn-stop" title="Остановить службу" disabled={serviceLoading} onClick={() => handleServiceAction('stop')}>⏹</button>
                                <button className="svc-btn svc-btn-restart" title="Перезапустить службу" disabled={serviceLoading} onClick={() => handleServiceAction('restart')}>🔄</button>
                            </>
                        )}
                        {serviceStatus === 'Stopped' && (
                            <button className="svc-btn svc-btn-start" title="Запустить службу" disabled={serviceLoading} onClick={() => handleServiceAction('start')}>▶</button>
                        )}
                    </div>
                    <div className="vm-badge">{runningCount}/{vms.length} Машин</div>
                </div>
            </header>

            {/* Navigation - Professional Tabs */}
            <nav className="tabs-nav">
                <button
                    className={`tab-btn ${activeTab === 'dashboard' ? 'active' : ''}`}
                    onClick={() => setActiveTab('dashboard')}
                >
                    Панель
                </button>
                <button
                    className={`tab-btn ${activeTab === 'backups' ? 'active' : ''}`}
                    onClick={() => setActiveTab('backups')}
                >
                    Бэкапы
                </button>
                <button
                    className={`tab-btn ${activeTab === 'logs' ? 'active' : ''}`}
                    onClick={() => setActiveTab('logs')}
                >
                    Журнал
                </button>
                <button
                    className={`tab-btn ${activeTab === 'settings' ? 'active' : ''}`}
                    onClick={() => setActiveTab('settings')}
                >
                    Настройки
                </button>
            </nav>

            <main className="content-area">
                {activeTab === 'dashboard' && (
                    <div>
                        <div className="main-toolbar">
                            <div className="search-box">
                                <span className="search-icon">⌕</span>
                                <input
                                    type="text"
                                    placeholder="Поиск машин..."
                                    value={filter}
                                    onChange={(e) => setFilter(e.target.value)}
                                />
                            </div>
                            <div className="toolbar-btns">
                                <button
                                    className="t-btn"
                                    style={{ background: 'var(--primary)', color: 'white', borderColor: 'var(--primary)' }}
                                    onClick={() => setShowDeployModal(true)}
                                >
                                    + Создать ВМ
                                </button>
                                <div className="filter-dropdown-wrapper">
                                    <button
                                        className={`t-btn ${stateFilter !== 'all' ? 'filter-active' : ''}`}
                                        onClick={() => setShowFilterDropdown(!showFilterDropdown)}
                                    >
                                        Фильтр: {stateFilter === 'all' ? 'Все' : stateFilter === 'running' ? 'Активные' : 'Выключены'} ▾
                                    </button>
                                    {showFilterDropdown && (
                                        <div className="filter-dropdown">
                                            <button onClick={() => { setStateFilter('all'); setShowFilterDropdown(false); }}>
                                                <span>Все машины</span>
                                                <span className="badge-count">{vms.length}</span>
                                            </button>
                                            <button onClick={() => { setStateFilter('running'); setShowFilterDropdown(false); }}>
                                                <span>Активные</span>
                                                <span className="badge-count" style={{ color: 'var(--success)' }}>{runningCount}</span>
                                            </button>
                                            <button onClick={() => { setStateFilter('stopped'); setShowFilterDropdown(false); }}>
                                                <span>Выключены</span>
                                                <span className="badge-count" style={{ color: 'var(--text-muted)' }}>{stoppedCount}</span>
                                            </button>
                                        </div>
                                    )}
                                </div>
                            </div>
                        </div>

                        <div className="stats-insights-grid">
                            <div className="stats-insight-card">
                                <div className="si-title">Состояние ВМ</div>
                                <div className="si-main"><b>{runningCount}</b> / {totalVMs} активны</div>
                                <div className="si-sub">Выключено: {stoppedCount}</div>
                                <div className="si-track"><div className="si-fill" style={{ width: `${runningPct}%` }}></div></div>
                            </div>

                            <div className="stats-insight-card">
                                <div className="si-title">Средняя загрузка CPU (ВМ)</div>
                                <div className="si-main"><b>{avgVmCpu.toFixed(1)}%</b></div>
                                <div className="si-sub">Пиковая ВМ: {topCpuVm ? `${topCpuVm.name} (${Number(topCpuVm.cpuUsage || 0).toFixed(1)}%)` : '—'}</div>
                            </div>

                            <div className="stats-insight-card">
                                <div className="si-title">Назначенная память ВМ</div>
                                <div className="si-main"><b>{formatMemory(totalAssignedMem)}</b></div>
                                <div className="si-sub">Топ по RAM: {topRamVm ? `${topRamVm.name} (${formatMemory(Number(topRamVm.memoryAssigned || 0))})` : '—'}</div>
                            </div>

                            <div className="stats-insight-card">
                                <div className="si-title">Диски хоста</div>
                                <div className="si-main"><b>{diskAgg.used.toFixed(0)} / {diskAgg.total.toFixed(0)} GB</b></div>
                                <div className="si-sub">Свободно: {diskAgg.free.toFixed(0)} GB • Использовано: {diskUsedPct.toFixed(1)}%</div>
                                <div className="si-track"><div className="si-fill si-fill-disk" style={{ width: `${diskUsedPct}%` }}></div></div>
                            </div>

                            <div className="stats-insight-card">
                                <div className="si-title">Health Check</div>
                                <div className="si-main"><b>{healthReport?.overall?.toUpperCase() || 'N/A'}</b></div>
                                <div className="si-sub">OK: {healthOk} • WARN: {healthWarn} • ERR: {healthErr}</div>
                            </div>
                        </div>

                        {error && <div className="error-banner" style={{ color: 'var(--danger)', padding: '8px 0', fontWeight: 600 }}>⚠ {error}</div>}

                        {hostInfo && (
                            <div className="host-stats-bar">
                                <div className="host-stat">
                                    <span className="hs-label">ЦПУ</span>
                                    <span className="hs-value">{hostInfo.cpuUsage ?? 0}%</span>
                                    <div className="hs-bar"><div className="hs-fill" style={{ width: `${hostInfo.cpuUsage ?? 0}%`, background: (hostInfo.cpuUsage ?? 0) > 80 ? 'var(--danger)' : 'var(--primary)' }}></div></div>
                                </div>
                                <div className="host-stat">
                                    <span className="hs-label">ОЗУ</span>
                                    <span className="hs-value">{hostInfo.ramUsePct ?? 0}%</span>
                                    <div className="hs-bar"><div className="hs-fill" style={{ width: `${hostInfo.ramUsePct ?? 0}%`, background: (hostInfo.ramUsePct ?? 0) > 85 ? 'var(--danger)' : 'var(--success)' }}></div></div>
                                </div>
                                {(hostInfo.disks || []).map((d: any) => {
                                    const total = Number(d.totalGB) || 0;
                                    const used = Number(d.usedGB) || Math.max(total - (Number(d.freeGB) || 0), 0);
                                    const free = Math.max(total - used, 0);
                                    const usedPct = total > 0 ? (used / total) * 100 : 0;
                                    const freePct = Math.max(100 - usedPct, 0);
                                    return (
                                        <div className="host-stat disk-stat" key={d.drive}>
                                            <div className="hs-disk-top">
                                                <span className="hs-label">Заполненность {d.drive}</span>
                                                <span className="hs-value">{(Number(d.usePct) || 0).toFixed(1)}%</span>
                                            </div>
                                            <div className="hs-stack-track">
                                                <div className="hs-stack-used" style={{ width: `${usedPct}%` }}>
                                                    {usedPct > 18 ? `${used.toFixed(0)} GB` : ''}
                                                </div>
                                                <div className="hs-stack-free" style={{ width: `${freePct}%` }}>
                                                    {freePct > 16 ? `${free.toFixed(0)} GB` : ''}
                                                </div>
                                            </div>
                                            <div className="hs-disk-meta">
                                                <span>исп: {used.toFixed(0)} GB</span>
                                                <span>своб: {free.toFixed(0)} GB</span>
                                                <span>всего: {total.toFixed(0)} GB</span>
                                            </div>
                                        </div>
                                    );
                                })}
                                <div className="host-stat">
                                    <span className="hs-label">ВМ</span>
                                    <span className="hs-value">{runningCount}/{vms.length}</span>
                                </div>
                                <div className="host-stat">
                                    <span className="hs-label">Uptime</span>
                                    <span className="hs-value">{hostInfo.uptime || '—'}</span>
                                </div>
                            </div>
                        )}

                        {/* Health Check Widget */}
                        {healthReport && (
                            <div className="health-widget">
                                <div className="health-header">
                                    <span className="health-title">
                                        {healthReport.overall === 'ok' ? '✅' : healthReport.overall === 'warning' ? '⚠️' : '🔴'} Health Check
                                    </span>
                                    <button className="health-refresh" onClick={fetchHealth} disabled={healthLoading} title="Обновить">
                                        {healthLoading ? '...' : '↻'}
                                    </button>
                                </div>
                                <div className="health-checks">
                                    {(healthReport.checks || []).map((c, i) => (
                                        <div key={i} className={`health-check-item health-${c.status}`}>
                                            <span className="health-icon">
                                                {c.status === 'ok' ? '✅' : c.status === 'warning' ? '⚠️' : '❌'}
                                            </span>
                                            <span className="health-name">{c.name}</span>
                                            <span className="health-value">{c.value}</span>
                                            {c.status !== 'ok' && <span className="health-msg">{c.message}</span>}
                                        </div>
                                    ))}
                                </div>
                            </div>
                        )}

                        {vmLoading && vms.length === 0 ? (
                            <div className="vm-table-wrapper">
                                <div className="skeleton-table">
                                    {[1,2,3,4,5].map(i => (
                                        <div key={i} className="skeleton-row">
                                            <div className="skeleton-cell sk-dot"></div>
                                            <div className="skeleton-cell sk-name"></div>
                                            <div className="skeleton-cell sk-status"></div>
                                            <div className="skeleton-cell sk-metric"></div>
                                            <div className="skeleton-cell sk-metric"></div>
                                            <div className="skeleton-cell sk-controls"></div>
                                            <div className="skeleton-cell sk-actions"></div>
                                        </div>
                                    ))}
                                </div>
                            </div>
                        ) : (
                        <div className="vm-table-wrapper">
                            <table className="vm-table">
                                <thead>
                                    <tr>
                                        <th style={{ width: '30px' }}></th>
                                        <th>Имя</th>
                                        <th style={{ width: '110px' }}>Статус</th>
                                        <th style={{ width: '80px' }}>ЦПУ</th>
                                        <th style={{ width: '100px' }}>Память</th>
                                        <th style={{ width: '260px' }}>Управление</th>
                                        <th style={{ width: '120px' }}>Действия</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {filteredVMs.map((vm) => {
                                        const running = vm.state === 'Running' || vm.state === '2';
                                        const stopped = vm.state === 'Off' || vm.state === '3';
                                        const isLoading = actionLoading === vm.name;
                                        const formatMem = (b: number) => {
                                            const gb = b / (1024 * 1024 * 1024);
                                            return gb >= 0.1 ? `${gb.toFixed(1)} GB` : `${(b / (1024 * 1024)).toFixed(0)} MB`;
                                        };
                                        return (
                                            <tr key={vm.name} className={running ? 'vm-row-running' : 'vm-row-stopped'}>
                                                <td>
                                                    <span className="vm-table-dot" style={{ background: running ? 'var(--success)' : '#cbd5e1' }}></span>
                                                </td>
                                                <td>
                                                    <span className="vm-table-name">{vm.name}</span>
                                                </td>
                                                <td>
                                                    <span className={`vm-table-status ${running ? 'st-running' : stopped ? 'st-stopped' : 'st-transition'}`}>
                                                        {running ? 'Активна' : stopped ? 'Выключена' : 'Переход...'}
                                                    </span>
                                                </td>
                                                <td>
                                                    <span className="vm-table-metric">{vm.cpuUsage}%</span>
                                                </td>
                                                <td>
                                                    <span className="vm-table-metric">{formatMem(vm.memoryAssigned)}</span>
                                                </td>
                                                <td>
                                                    <div className="vm-table-controls">
                                                        {stopped ? (
                                                            <button className="vt-btn vt-start" onClick={() => handleAction('start', vm.name)} disabled={isLoading}>▶ Запустить</button>
                                                        ) : (
                                                            <button className="vt-btn vt-active" disabled>Активна</button>
                                                        )}
                                                        <button className="vt-btn vt-stop" onClick={() => handleAction('stop', vm.name)} disabled={stopped || isLoading} title="Выключить">■</button>
                                                        <button className="vt-btn vt-restart" onClick={() => handleAction('restart', vm.name)} disabled={stopped || isLoading} title="Перезагрузить">↻</button>
                                                    </div>
                                                </td>
                                                <td>
                                                    <div className="vm-table-actions">
                                                        <button className="vta-btn" onClick={() => handleBackupOpen(vm.name)} title="Бэкап">💾</button>
                                                        <button className="vta-btn" onClick={() => handleDetailOpen(vm.name)} title="Параметры">📋</button>
                                                        <button className="vta-btn" onClick={() => handleSnapshotOpen(vm.name)} title="Снимок">📸</button>
                                                        <button className="vta-btn" onClick={() => handleRenameOpen(vm.name)} title="Переименовать">✏️</button>
                                                        <button className="vta-btn vta-danger" onClick={async () => {
                                                            if (window.confirm(`Удалить виртуальную машину "${vm.name}"? Это действие необратимо!`)) {
                                                                try {
                                                                    setActionLoading(vm.name);
                                                                    await DeleteVM(vm.name);
                                                                    await fetchVMs();
                                                                } catch (err) {
                                                                    setError('Ошибка удаления: ' + (err instanceof Error ? err.message : String(err)));
                                                                } finally {
                                                                    setActionLoading(null);
                                                                }
                                                            }
                                                        }} title="Удалить" disabled={isLoading}>🗑️</button>
                                                    </div>
                                                </td>
                                            </tr>
                                        );
                                    })}
                                </tbody>
                            </table>
                            {filteredVMs.length === 0 && !error && (
                                <div className="empty-state">Нет совпадений.</div>
                            )}
                        </div>
                        )}
                    </div>
                )}

                {activeTab === 'backups' && (
                    <div className="backups-page">
                        {/* Section 1: Create Backup */}
                        <div className="settings-section">
                            <h3 className="section-title">Создать бэкап</h3>
                            <div className="backup-vm-grid">
                                {vms.map(vm => (
                                    <div key={vm.name} className="backup-vm-row">
                                        <div className="backup-vm-info">
                                            <span style={{ width: '8px', height: '8px', display: 'inline-block', borderRadius: '50%', background: isRunning(vm.state) ? 'var(--success)' : '#cbd5e1' }}></span>
                                            <span className="backup-vm-name" style={{ marginLeft: '10px', fontWeight: 700 }}>{vm.name}</span>
                                            <span style={{ marginLeft: '15px', color: 'var(--text-muted)', fontSize: '11px' }}>{vm.state}</span>
                                        </div>
                                        <div className="backup-vm-actions">
                                            <input
                                                type="text"
                                                className="backup-dest-input"
                                                placeholder="Путь хранилища..."
                                                defaultValue="D:\Backups"
                                                id={`dest-${vm.name}`}
                                            />
                                            <button
                                                className="btn-backup-now"
                                                onClick={async () => {
                                                    const input = document.getElementById(`dest-${vm.name}`) as HTMLInputElement;
                                                    try {
                                                        await BackupNow(vm.name, input?.value || 'D:\\Backups');
                                                        alert(`Бэкап запущен: ${vm.name}`);
                                                    } catch (e) {
                                                        setError(`Ошибка бэкапа: ${e}`);
                                                    }
                                                }}
                                            >
                                                Бэкап сейчас
                                            </button>
                                        </div>
                                    </div>
                                ))}
                            </div>
                        </div>

                        {/* Section 2: Restore from Backup */}
                        <div className="settings-section" style={{ marginTop: '16px' }}>
                            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '12px' }}>
                                <h3 className="section-title" style={{ margin: 0 }}>Восстановление из бэкапа</h3>
                                <div style={{ display: 'flex', gap: '6px', alignItems: 'center' }}>
                                    <input
                                        type="text"
                                        className="backup-dest-input"
                                        placeholder="Папка с бэкапами..."
                                        value={backupScanDir}
                                        onChange={e => setBackupScanDir(e.target.value)}
                                        onKeyDown={e => e.key === 'Enter' && fetchBackups()}
                                        style={{ width: '280px' }}
                                    />
                                    <button
                                        className="btn-backup-now"
                                        style={{ padding: '0 10px', minWidth: 'auto' }}
                                        onClick={async () => {
                                            try {
                                                const dir = await BrowseDirectory('Выберите папку с бэкапами');
                                                if (dir) { setBackupScanDir(dir); }
                                            } catch {}
                                        }}
                                        title="Обзор..."
                                    >📁</button>
                                    <button className="btn-backup-now" onClick={fetchBackups} disabled={backupsLoading}>
                                        {backupsLoading ? '...' : '↻ Обновить'}
                                    </button>
                                </div>
                            </div>

                            {backupsLoading && backupsList.length === 0 ? (
                                <div style={{ padding: '30px', textAlign: 'center', color: 'var(--text-muted)' }}>Сканирование...</div>
                            ) : backupsList.length > 0 ? (
                                <div className="restore-grid">
                                    {Object.entries(
                                        backupsList.reduce((acc, b) => {
                                            if (!acc[b.vmName]) acc[b.vmName] = [];
                                            acc[b.vmName].push(b);
                                            return acc;
                                        }, {} as Record<string, core.BackupFileInfo[]>)
                                    ).map(([vmName, files]) => (
                                        <div key={vmName} className="restore-vm-card">
                                            <div className="restore-vm-header">
                                                <span className="restore-vm-icon">💾</span>
                                                <span className="restore-vm-name">{vmName}</span>
                                                <span className="restore-vm-count">{files.length} {files.length === 1 ? 'бэкап' : files.length < 5 ? 'бэкапа' : 'бэкапов'}</span>
                                            </div>
                                            <div className="restore-file-list">
                                                {files.sort((a, b) => b.date.localeCompare(a.date)).map((f, i) => (
                                                    <div key={i} className="restore-file-row">
                                                        <div className="restore-file-info">
                                                            <span className="restore-file-name">{f.fileName}</span>
                                                            <span className="restore-file-meta">{formatFileSize(f.size)} • {f.date}</span>
                                                        </div>
                                                        <button className="restore-btn" onClick={() => handleRestoreOpen(f)}>
                                                            ♻ Восстановить
                                                        </button>
                                                    </div>
                                                ))}
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            ) : (
                                <div style={{ padding: '30px', textAlign: 'center', color: 'var(--text-muted)', fontSize: '13px' }}>
                                    Бэкапы не найдены в <strong>{backupScanDir}</strong>
                                </div>
                            )}
                        </div>
                    </div>
                )}

                {activeTab === 'logs' && <ActivityLog />}
                {activeTab === 'settings' && <Settings />}
            </main>

            {/* Rename Modal */}
            {renameModal && (
                <div className="log-modal-overlay" onClick={() => setRenameModal(null)}>
                    <div className="log-modal-content" style={{ maxWidth: '400px' }} onClick={e => e.stopPropagation()}>
                        <div className="log-modal-header">
                            <h3>Переименовать ВМ</h3>
                            <button className="modal-close" onClick={() => setRenameModal(null)} style={{ background: 'none', border: 'none', fontSize: '18px' }}>×</button>
                        </div>
                        <div className="log-modal-body">
                            <div className="form-group" style={{ gridTemplateColumns: '1fr' }}>
                                <label>Новое имя</label>
                                <input
                                    type="text"
                                    value={newName}
                                    onChange={e => setNewName(e.target.value)}
                                    autoFocus
                                    style={{ width: '100%' }}
                                />
                            </div>
                        </div>
                        <div className="log-modal-footer">
                            <button className="t-btn" onClick={() => setRenameModal(null)} style={{ marginRight: '8px' }}>Отмена</button>
                            <button className="t-btn" style={{ background: 'var(--primary)', color: 'white', borderColor: 'var(--primary)' }} onClick={handleRenameStart} disabled={!newName || newName === renameModal}>
                                Переименовать
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {/* Snapshot Modal */}
            {snapshotModal && (
                <div className="log-modal-overlay" onClick={() => setSnapshotModal(null)}>
                    <div className="log-modal-content" style={{ maxWidth: '400px' }} onClick={e => e.stopPropagation()}>
                        <div className="log-modal-header">
                            <h3>Создать снимок</h3>
                            <button className="modal-close" onClick={() => setSnapshotModal(null)} style={{ background: 'none', border: 'none', fontSize: '18px' }}>×</button>
                        </div>
                        <div className="log-modal-body">
                            <div className="form-group" style={{ gridTemplateColumns: '1fr' }}>
                                <label>Имя снимка</label>
                                <input
                                    type="text"
                                    value={snapshotName}
                                    onChange={e => setSnapshotName(e.target.value)}
                                    autoFocus
                                    style={{ width: '100%' }}
                                />
                            </div>
                        </div>
                        <div className="log-modal-footer">
                            <button className="t-btn" onClick={() => setSnapshotModal(null)} style={{ marginRight: '8px' }}>Отмена</button>
                            <button className="t-btn" style={{ background: 'var(--primary)', color: 'white', borderColor: 'var(--primary)' }} onClick={handleSnapshotStart}>
                                Создать
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {/* Deploy Modal */}
            {showDeployModal && (
                <div className="log-modal-overlay" onClick={() => setShowDeployModal(false)}>
                    <div className="log-modal-content" style={{ maxWidth: '500px' }} onClick={e => e.stopPropagation()}>
                        <div className="log-modal-header">
                            <h3>Создать виртуальную машину</h3>
                            <button className="modal-close" onClick={() => setShowDeployModal(false)} style={{ background: 'none', border: 'none', fontSize: '18px' }}>×</button>
                        </div>
                        <div className="log-modal-body">
                            <div className="settings-section" style={{ background: 'transparent', padding: 0, border: 'none' }}>
                                <div className="form-group" style={{ gridTemplateColumns: '140px 1fr' }}>
                                    <label>Имя ВМ</label>
                                    <input
                                        type="text"
                                        value={deployForm.name}
                                        onChange={e => setDeployForm({...deployForm, name: e.target.value})}
                                    />
                                </div>
                                <div className="form-group" style={{ gridTemplateColumns: '140px 1fr' }}>
                                    <label>Тип ОС</label>
                                    <select value={deployForm.osType} onChange={e => setDeployForm({...deployForm, osType: e.target.value})}>
                                        <option value="windows">Windows</option>
                                        <option value="linux">Linux</option>
                                    </select>
                                </div>
                                <div className="form-group" style={{ gridTemplateColumns: '140px 1fr' }}>
                                    <label>ЦП / ОЗУ</label>
                                    <div style={{ display: 'flex', gap: '10px' }}>
                                        <select value={deployForm.cpu} onChange={e => setDeployForm({...deployForm, cpu: parseInt(e.target.value)})} style={{ flex: 1 }}>
                                            <option value="1">1 Ядро</option>
                                            <option value="2">2 Ядра</option>
                                            <option value="4">4 Ядра</option>
                                        </select>
                                        <input type="number" value={deployForm.ram} onChange={e => setDeployForm({...deployForm, ram: parseInt(e.target.value)})} style={{ width: '80px' }} />
                                        <span style={{ alignSelf: 'center' }}>GB</span>
                                    </div>
                                </div>
                                <div className="form-group" style={{ gridTemplateColumns: '140px 1fr' }}>
                                    <label>Папка хранения</label>
                                    <input
                                        type="text"
                                        value={deployForm.storagePath}
                                        onChange={e => setDeployForm({...deployForm, storagePath: e.target.value})}
                                        placeholder="D:\\Hyper-V"
                                    />
                                </div>
                                <div className="form-group" style={{ gridTemplateColumns: '140px 1fr' }}>
                                    <label>Диски (VHDX)</label>
                                    <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
                                        {deployDisks.map((size, idx) => (
                                            <div key={idx} style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                                                <span style={{ fontSize: '11px', color: 'var(--text-dim)', minWidth: '55px' }}>Диск {idx + 1}</span>
                                                <input
                                                    type="number"
                                                    value={size}
                                                    onChange={e => {
                                                        const newDisks = [...deployDisks];
                                                        newDisks[idx] = parseInt(e.target.value) || 1;
                                                        setDeployDisks(newDisks);
                                                    }}
                                                    min={1}
                                                    style={{ width: '80px' }}
                                                />
                                                <span style={{ fontSize: '11px', color: 'var(--text-dim)' }}>GB</span>
                                                {deployDisks.length > 1 && (
                                                    <button
                                                        type="button"
                                                        onClick={() => setDeployDisks(deployDisks.filter((_, i) => i !== idx))}
                                                        style={{ background: 'none', border: 'none', color: '#e74c3c', cursor: 'pointer', fontSize: '14px', padding: '2px 6px' }}
                                                        title="Удалить диск"
                                                    >✕</button>
                                                )}
                                            </div>
                                        ))}
                                        <button
                                            type="button"
                                            onClick={() => setDeployDisks([...deployDisks, 127])}
                                            style={{ alignSelf: 'flex-start', background: 'none', border: '1px dashed var(--primary)', color: 'var(--primary)', borderRadius: '4px', padding: '3px 12px', fontSize: '11px', cursor: 'pointer' }}
                                        >+ Добавить диск</button>
                                    </div>
                                </div>
                                <div className="form-group" style={{ gridTemplateColumns: '140px 1fr' }}>
                                    <label>Сеть</label>
                                    <select value={deployForm.switch} onChange={e => setDeployForm({...deployForm, switch: e.target.value})}>
                                        <option value="Default Switch">Default Switch</option>
                                        <option value="Internal">Internal</option>
                                    </select>
                                </div>
                            </div>
                            {deployLoading && <div style={{ color: 'var(--primary)', fontWeight: 600, marginTop: '10px' }}>Создание ВМ...</div>}
                        </div>
                        <div className="log-modal-footer">
                            <button className="t-btn" onClick={() => setShowDeployModal(false)} style={{ marginRight: '8px' }}>Отмена</button>
                            <button className="t-btn" style={{ background: 'var(--primary)', color: 'white', borderColor: 'var(--primary)' }} onClick={handleDeployStart} disabled={deployLoading || !deployForm.name || !deployForm.storagePath}>
                                {deployLoading ? 'Создание...' : 'Создать ВМ'}
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {/* Backup Modal */}
            {backupModal && (
                <div className="log-modal-overlay" onClick={() => setBackupModal(null)}>
                    <div className="log-modal-content" style={{ maxWidth: '450px' }} onClick={e => e.stopPropagation()}>
                        <div className="log-modal-header">
                            <h3>Бэкап: {backupModal}</h3>
                            <button className="modal-close" onClick={() => setBackupModal(null)} style={{ background: 'none', border: 'none', fontSize: '18px' }}>×</button>
                        </div>
                        <div className="log-modal-body">
                            <div className="form-group" style={{ gridTemplateColumns: '1fr' }}>
                                <label>Путь хранилища</label>
                                <input
                                    type="text"
                                    value={backupDest}
                                    onChange={e => setBackupDest(e.target.value)}
                                    style={{ width: '100%' }}
                                />
                            </div>
                            {backupStatus === 'starting' && <div style={{ color: 'var(--info)', marginTop: '10px' }}>Запуск...</div>}
                            {backupStatus === 'started' && <div style={{ color: 'var(--success)', marginTop: '10px' }}>Задача отправлена в фоновый процесс.</div>}
                            {backupStatus && backupStatus.startsWith('error') && <div style={{ color: 'var(--danger)', marginTop: '10px' }}>{backupStatus}</div>}
                        </div>
                        <div className="log-modal-footer">
                            <button className="t-btn" onClick={() => setBackupModal(null)} style={{ marginRight: '8px' }}>Закрыть</button>
                            <button className="t-btn" style={{ background: 'var(--orange-accent)', color: 'white', borderColor: 'var(--orange-accent)' }} onClick={handleBackupStart} disabled={backupStatus === 'starting'}>
                                Запустить бэкап
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {/* VM Detail Modal */}
            {detailVM && (
                <div className="log-modal-overlay" onClick={() => setDetailVM(null)}>
                    <div className="log-modal-content" style={{ maxWidth: '700px' }} onClick={e => e.stopPropagation()}>
                        <div className="log-modal-header">
                            <h3>Параметры: {detailVM.name}</h3>
                            <button className="modal-close" onClick={() => setDetailVM(null)} style={{ background: 'none', border: 'none', fontSize: '18px' }}>×</button>
                        </div>
                        <div className="log-modal-body">
                            <div className="detail-grid">
                                <div className="log-detail-row">
                                    <span className="log-detail-label">Статус</span>
                                    <span className="log-detail-value">{detailVM.state}</span>
                                </div>
                                <div className="log-detail-row">
                                    <span className="log-detail-label">Аптайм</span>
                                    <span className="log-detail-value">{detailVM.uptime || 'Н/Д'}</span>
                                </div>
                                <div className="log-detail-row">
                                    <span className="log-detail-label">Поколение / Версия</span>
                                    <span className="log-detail-value">v{detailVM.version} (Gen {detailVM.generation})</span>
                                </div>
                                <div className="log-detail-row">
                                    <span className="log-detail-label">Нагрузка</span>
                                    <span className="log-detail-value">ЦП: {detailVM.cpuUsage}% | ОЗУ: {formatMemory(detailVM.memoryAssigned)}</span>
                                </div>
                            </div>

                            <div className="detail-section">
                                <h4>Хранилище</h4>
                                <div className="detail-list">
                                    {detailVM.hardDrives?.map((d: string, i: number) => (
                                        <div key={i} className="detail-list-item">{d}</div>
                                    )) || <div className="empty-list">Нет дисков</div>}
                                </div>
                            </div>

                            <div className="detail-section">
                                <h4>Сетевые адаптеры</h4>
                                <div className="detail-list">
                                    {detailVM.networkAdapters?.map((n: string, i: number) => (
                                        <div key={i} className="detail-list-item">{n}</div>
                                    )) || <div className="empty-list">Нет адаптеров</div>}
                                </div>
                            </div>

                            <div className="detail-section">
                                <h4>Снимки</h4>
                                <div className="detail-list">
                                    {detailVM.snapshots?.map((s: string, i: number) => (
                                        <div key={i} className="detail-list-item">{s}</div>
                                    )) || <div className="empty-list">Нет снимков</div>}
                                </div>
                            </div>
                        </div>
                        <div className="log-modal-footer">
                            <button className="t-btn" onClick={() => setDetailVM(null)}>Закрыть</button>
                        </div>
                    </div>
                </div>
            )}

            {/* Restore Modal */}
            {restoreModal && (
                <div className="log-modal-overlay" onClick={() => setRestoreModal(null)}>
                    <div className="log-modal-content" style={{ maxWidth: '500px' }} onClick={e => e.stopPropagation()}>
                        <div className="log-modal-header">
                            <h3>Восстановить ВМ</h3>
                            <button className="modal-close" onClick={() => setRestoreModal(null)} style={{ background: 'none', border: 'none', fontSize: '18px' }}>×</button>
                        </div>
                        <div className="log-modal-body">
                            <div className="settings-section" style={{ background: 'transparent', padding: 0, border: 'none' }}>
                                <div className="form-group" style={{ gridTemplateColumns: '1fr' }}>
                                    <label style={{ fontWeight: 600, marginBottom: '4px' }}>Архив</label>
                                    <div style={{ fontSize: '12px', color: 'var(--text-muted)', wordBreak: 'break-all', padding: '6px 8px', background: 'var(--bg-secondary)', borderRadius: '4px' }}>
                                        {restoreModal.fileName}
                                        <span style={{ marginLeft: '8px', color: 'var(--text-dim)' }}>({formatFileSize(restoreModal.size)})</span>
                                    </div>
                                </div>
                                <div className="form-group" style={{ gridTemplateColumns: '160px 1fr', marginTop: '10px' }}>
                                    <label>Новое имя ВМ</label>
                                    <input
                                        type="text"
                                        value={restoreNewName}
                                        onChange={e => setRestoreNewName(e.target.value)}
                                        placeholder={`${restoreModal.vmName} (оставьте пустым = оригинальное)`}
                                    />
                                </div>
                                <div className="form-group" style={{ gridTemplateColumns: '160px 1fr' }}>
                                    <label>Путь восстановления</label>
                                    <div style={{ display: 'flex', gap: '6px' }}>
                                        <input
                                            type="text"
                                            value={restorePath}
                                            onChange={e => setRestorePath(e.target.value)}
                                            placeholder="Пусто = путь Hyper-V по умолчанию"
                                            style={{ flex: 1 }}
                                        />
                                        <button
                                            className="btn-backup-now"
                                            style={{ padding: '0 10px', minWidth: 'auto', height: '30px' }}
                                            onClick={async () => {
                                                try {
                                                    const dir = await BrowseDirectory('Выберите папку для восстановления');
                                                    if (dir) setRestorePath(dir);
                                                } catch {}
                                            }}
                                            title="Обзор..."
                                        >📁</button>
                                    </div>
                                </div>
                            </div>
                            {restoreStatus === 'starting' && <div style={{ color: 'var(--info)', marginTop: '10px', fontWeight: 600 }}>Запуск восстановления...</div>}
                            {restoreStatus === 'started' && <div style={{ color: 'var(--success)', marginTop: '10px', fontWeight: 600 }}>Восстановление запущено в фоновом режиме. Следите за прогрессом в журнале.</div>}
                            {restoreStatus && restoreStatus.startsWith('error') && <div style={{ color: 'var(--danger)', marginTop: '10px' }}>{restoreStatus}</div>}
                        </div>
                        <div className="log-modal-footer">
                            <button className="t-btn" onClick={() => setRestoreModal(null)} style={{ marginRight: '8px' }}>Закрыть</button>
                            <button
                                className="t-btn"
                                style={{ background: 'var(--success)', color: 'white', borderColor: 'var(--success)' }}
                                onClick={handleRestoreStart}
                                disabled={restoreStatus === 'starting'}
                            >
                                {restoreStatus === 'starting' ? 'Запуск...' : 'Восстановить'}
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {detailLoading && (
                <div className="log-modal-overlay">
                    <div className="action-spinner"></div>
                </div>
            )}

            <footer className="app-footer">
                <div className="auto-update-dot"></div>
                <span>Подключено • Обновление 3с • Хост: {hostInfo?.computerName || 'Hyper-V'}</span>
            </footer>
        </div>
    );
}

export default App;
