import React from 'react';
import { core } from '../../wailsjs/go/models';

interface VMCardProps {
    vm: core.VM;
    onAction: (action: 'start' | 'stop' | 'restart', vmName: string) => void;
    onBackup?: (vmName: string) => void;
    onDetail?: (vmName: string) => void;
    onRename?: (vmName: string) => void;
    onSnapshot?: (vmName: string) => void;
    onDelete?: (vmName: string) => void;
    actionLoading: string | null;
}

const VMCard: React.FC<VMCardProps> = ({ vm, onAction, onBackup, onDetail, onRename, onSnapshot, onDelete, actionLoading }) => {
    const running = vm.state === 'Running' || vm.state === '2';
    const stopped = vm.state === 'Off' || vm.state === '3';

    const formatMemory = (bytes: number): string => {
        const gb = bytes / (1024 * 1024 * 1024);
        return gb >= 0.1 ? `${gb.toFixed(1)} GB` : `${(bytes / (1024 * 1024)).toFixed(0)} MB`;
    };

    const isLoading = actionLoading === vm.name;

    const [showMenu, setShowMenu] = React.useState(false);

    return (
        <div className={`vm-card-new ${running ? 'state-running' : 'state-stopped'}`}>
            <div className="card-accent-line"></div>
            <div className="card-row-top">
                <h2 className="vm-display-name">{vm.name}</h2>
                <div className="card-top-actions">
                    {onBackup && (
                        <button className="card-icon-btn" onClick={() => onBackup(vm.name)} title="Бэкап">
                            💾
                        </button>
                    )}
                    {onDetail && (
                        <button className="card-icon-btn" onClick={() => onDetail(vm.name)} title="Параметры">
                            📋
                        </button>
                    )}
                    <div className="quick-actions-wrapper">
                        <button className="card-icon-btn" onClick={() => setShowMenu(!showMenu)} title="Действия">
                            ⋮
                        </button>
                        {showMenu && (
                            <>
                                <div className="quick-actions-backdrop" onClick={() => setShowMenu(false)}></div>
                                <div className="quick-actions-menu">
                                    {onSnapshot && (
                                        <button className="qa-item" onClick={() => { setShowMenu(false); onSnapshot(vm.name); }}>
                                            📸 Снимок
                                        </button>
                                    )}
                                    {onRename && (
                                        <button className="qa-item" onClick={() => { setShowMenu(false); onRename(vm.name); }}>
                                            ✏️ Переименовать
                                        </button>
                                    )}
                                    <div className="qa-divider"></div>
                                    {onDelete && (
                                        <button className="qa-item qa-danger" onClick={() => { setShowMenu(false); onDelete(vm.name); }}>
                                            🗑️ Удалить
                                        </button>
                                    )}
                                </div>
                            </>
                        )}
                    </div>
                </div>
            </div>
            <div className="vm-status-info">
                <span className="status-indicator"></span>
                <span className="status-label-text">
                    {running ? 'Активна' : stopped ? 'Выключена' : 'Переход...'}
                </span>
            </div>
            <div className="vm-metrics-layout">
                <div className="metric-container">
                    <div className="metric-header-row">
                        <span className="m-icon">⚙</span>
                        <span className="m-label">ЦПУ</span>
                        <span className="m-value">{vm.cpuUsage}%</span>
                    </div>
                    <div className="m-bar-track">
                        <div
                            className="m-bar-fill cpu-fill"
                            style={{ width: `${Math.min(vm.cpuUsage, 100)}%` }}
                        ></div>
                    </div>
                </div>
                <div className="metric-container">
                    <div className="metric-header-row">
                        <span className="m-icon">📊</span>
                        <span className="m-label">Память</span>
                        <span className="m-value">{formatMemory(vm.memoryAssigned)}</span>
                    </div>
                    <div className="m-bar-track">
                        <div
                            className="m-bar-fill mem-fill"
                            style={{ width: `${Math.min((vm.memoryAssigned / (16 * 1024 * 1024 * 1024)) * 100, 100)}%` }}
                        ></div>
                    </div>
                </div>
            </div>
            <div className="vm-card-actions">
                <button
                    className={`action-btn-main ${stopped ? 'is-startable' : ''}`}
                    onClick={() => onAction('start', vm.name)}
                    disabled={!stopped || isLoading}
                >
                    {stopped ? '▶ Запустить' : 'Активна'}
                </button>
                <button
                    className="action-btn-square"
                    onClick={() => onAction('stop', vm.name)}
                    disabled={stopped || isLoading}
                    title="Выключить"
                >
                    ■
                </button>
                <button
                    className="action-btn-square"
                    onClick={() => onAction('restart', vm.name)}
                    disabled={stopped || isLoading}
                    title="Перезагрузить"
                >
                    ↻
                </button>
            </div>
            {isLoading && (
                <div className="card-action-overlay">
                    <div className="action-spinner"></div>
                </div>
            )}
        </div>
    );
};

export default VMCard;
