
import { useState, useEffect, useMemo } from 'react';
import { GetLogs, GetBackupLogs, PurgeLogs, GetLogCount } from '../../wailsjs/go/main/App';
import { storage } from '../../wailsjs/go/models';

const PAGE_SIZE = 20;

export function ActivityLog() {
    const [viewMode, setViewMode] = useState<'system' | 'backup'>('system');
    const [logs, setLogs] = useState<storage.OperationLog[]>([]);
    const [backupLogContent, setBackupLogContent] = useState<string>('');
    const [loading, setLoading] = useState(false);
    const [selectedLog, setSelectedLog] = useState<storage.OperationLog | null>(null);
    const [logCount, setLogCount] = useState(0);
    const [page, setPage] = useState(1);

    const fetchLogs = async () => {
        try {
            setLoading(true);
            if (viewMode === 'system') {
                const data = await GetLogs(1000);
                setLogs(data || []);
                try { const c = await GetLogCount(); setLogCount(c); } catch {}
            } else {
                const content = await GetBackupLogs();
                setBackupLogContent(content || 'Нет данных');
            }
        } catch (err) {
            console.error(err);
        } finally {
            setLoading(false);
        }
    };

    const handlePurge = async () => {
        if (!confirm('Очистить весь журнал операций?')) return;
        try {
            await PurgeLogs();
            setLogs([]);
            setLogCount(0);
            setPage(1);
        } catch (err) {
            console.error(err);
        }
    };

    const totalPages = Math.max(1, Math.ceil(logs.length / PAGE_SIZE));
    const pagedLogs = useMemo(() => {
        const start = (page - 1) * PAGE_SIZE;
        return logs.slice(start, start + PAGE_SIZE);
    }, [logs, page]);

    useEffect(() => {
        fetchLogs();
        const interval = setInterval(fetchLogs, 5000);
        return () => clearInterval(interval);
    }, [viewMode]); // Re-fetch when mode changes

    const formatDate = (ts: string) => {
        return new Date(ts).toLocaleString('ru-RU');
    };

    const openLogDetail = (log: storage.OperationLog) => {
        setSelectedLog(log);
    };

    const closeModal = () => {
        setSelectedLog(null);
    };

    return (
        <div className="activity-log-container">
            <div className="log-header">
                <div className="log-title-group">
                    <h2>Журнал операций</h2>
                    <div className="log-toggle">
                        <button
                            className={`toggle-btn ${viewMode === 'system' ? 'active' : ''}`}
                            onClick={() => setViewMode('system')}
                        >
                            Системные
                        </button>
                        <button
                            className={`toggle-btn ${viewMode === 'backup' ? 'active' : ''}`}
                            onClick={() => setViewMode('backup')}
                        >
                            Бэкапы
                        </button>
                    </div>
                </div>
                <div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
                    {viewMode === 'system' && logCount > 0 && (
                        <span style={{ fontSize: '11px', color: '#fff', background: 'rgba(0,0,0,0.35)', padding: '4px 10px', borderRadius: '12px', fontWeight: 600 }}>
                            {logCount} записей
                        </span>
                    )}
                    <button className="t-btn" onClick={fetchLogs} disabled={loading}>
                        Обновить
                    </button>
                    {viewMode === 'system' && (
                        <button className="t-btn" onClick={handlePurge} style={{ color: '#ef4444', borderColor: '#fecaca' }}>
                            Очистить
                        </button>
                    )}
                </div>
            </div>

            {viewMode === 'system' ? (
                <div className="log-container">
                    <table className="logs-table">
                        <thead>
                            <tr>
                                <th>Время</th>
                                <th>Тип</th>
                                <th>Машина</th>
                                <th>Результат</th>
                                <th>Сообщение</th>
                                <th></th>
                            </tr>
                        </thead>
                        <tbody>
                            {pagedLogs.map((log) => (
                                <tr key={log.ID}>
                                    <td className="col-time">{formatDate(log.Timestamp)}</td>
                                    <td>
                                        <span className={`status-badge ${log.Type.toLowerCase() === 'error' ? 'failed' : 'success'}`}>
                                            {log.Type}
                                        </span>
                                    </td>
                                    <td>{log.TargetVM || 'Система'}</td>
                                    <td>
                                        <span className={`status-badge ${log.Status === 'Success' ? 'success' : 'failed'}`}>
                                            {log.Status === 'Success' ? 'Успех' : 'Ошибка'}
                                        </span>
                                    </td>
                                    <td className="col-msg">{log.Message?.substring(0, 80)}{log.Message?.length > 80 ? '...' : ''}</td>
                                    <td>
                                        <button className="card-icon-btn" onClick={() => openLogDetail(log)} title="Подробнее">
                                            ›
                                        </button>
                                    </td>
                                </tr>
                            ))}
                            {logs.length === 0 && !loading && (
                                <tr>
                                    <td colSpan={6} className="empty-state">Нет записей</td>
                                </tr>
                            )}
                        </tbody>
                    </table>
                    {totalPages > 1 && (
                        <div className="log-pagination">
                            <button
                                className="pg-btn"
                                disabled={page <= 1}
                                onClick={() => setPage(1)}
                                title="Первая"
                            >«</button>
                            <button
                                className="pg-btn"
                                disabled={page <= 1}
                                onClick={() => setPage(p => p - 1)}
                                title="Назад"
                            >‹</button>
                            {(() => {
                                const pages: number[] = [];
                                let start = Math.max(1, page - 2);
                                let end = Math.min(totalPages, start + 4);
                                if (end - start < 4) start = Math.max(1, end - 4);
                                for (let i = start; i <= end; i++) pages.push(i);
                                return pages.map(p => (
                                    <button
                                        key={p}
                                        className={`pg-btn ${p === page ? 'pg-active' : ''}`}
                                        onClick={() => setPage(p)}
                                    >{p}</button>
                                ));
                            })()}
                            <button
                                className="pg-btn"
                                disabled={page >= totalPages}
                                onClick={() => setPage(p => p + 1)}
                                title="Вперёд"
                            >›</button>
                            <button
                                className="pg-btn"
                                disabled={page >= totalPages}
                                onClick={() => setPage(totalPages)}
                                title="Последняя"
                            >»</button>
                            <span className="pg-info">Стр. {page} из {totalPages} ({logs.length} записей)</span>
                        </div>
                    )}
                </div>
            ) : (
                <div className="log-container">
                    <div className="backup-log-viewer">
                        <pre className="backup-log-content">
                            {backupLogContent}
                        </pre>
                    </div>
                </div>
            )}

            {/* Modal for full log text */}
            {selectedLog && (
                <div className="log-modal-overlay" onClick={closeModal}>
                    <div className="log-modal-content" onClick={(e) => e.stopPropagation()}>
                        <div className="log-modal-header">
                            <h3>Детали события</h3>
                            <button className="modal-close" onClick={closeModal}>✕</button>
                        </div>
                        <div className="log-modal-body">
                            <div className="detail-grid">
                                <div className="log-detail-row">
                                    <span className="log-detail-label">ID</span>
                                    <span className="log-detail-value">#{selectedLog.ID}</span>
                                </div>
                                <div className="log-detail-row">
                                    <span className="log-detail-label">Дата</span>
                                    <span className="log-detail-value">{formatDate(selectedLog.Timestamp)}</span>
                                </div>
                                <div className="log-detail-row">
                                    <span className="log-detail-label">Тип</span>
                                    <span className="log-detail-value">{selectedLog.Type}</span>
                                </div>
                                <div className="log-detail-row">
                                    <span className="log-detail-label">Объект</span>
                                    <span className="log-detail-value">{selectedLog.TargetVM || 'Система'}</span>
                                </div>
                                <div className="log-detail-row">
                                    <span className="log-detail-label">Результат</span>
                                    <span className={`status-badge ${selectedLog.Status === 'Success' ? 'success' : 'failed'}`}>
                                        {selectedLog.Status}
                                    </span>
                                </div>
                            </div>
                            <div className="detail-section">
                                <h4>Полное сообщение</h4>
                                <pre className="detail-list-item" style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}>
                                    {selectedLog.Message}
                                </pre>
                            </div>
                        </div>
                        <div className="log-modal-footer">
                            <button className="t-btn" onClick={() => navigator.clipboard.writeText(selectedLog.Message || '')}>
                                📋 Копировать
                            </button>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}
