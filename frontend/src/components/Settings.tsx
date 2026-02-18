
import { useState, useEffect } from 'react';
import { GetSettings, SaveSettings, GetVMs, SetSchedule, GetSchedules, DeleteSchedule, UpdateSchedule, TestTelegram, TestS3, TestSMB, TestWebDAV } from '../../wailsjs/go/main/App';
import { storage, core } from '../../wailsjs/go/models';

export function Settings() {
    const [vms, setVms] = useState<core.VM[]>([]);
    const [schedules, setSchedules] = useState<storage.Schedule[]>([]);
    const [loading, setLoading] = useState(false);
    const [message, setMessage] = useState('');

    // Form state
    const [apiKey, setApiKey] = useState('');
    const [mode, setMode] = useState('standalone');
    const [port, setPort] = useState('9000');
    const [theme, setTheme] = useState('dark');
    const [retentionCount, setRetentionCount] = useState(3);
    const [archiver, setArchiver] = useState('zip');
    const [compressionLevel, setCompressionLevel] = useState(5);
    const [tgBotToken, setTgBotToken] = useState('');
    const [tgChatID, setTgChatID] = useState('');
    const [tgEnabled, setTgEnabled] = useState(false);
    const [tgOnlyErrors, setTgOnlyErrors] = useState(false);
    const [s3Enabled, setS3Enabled] = useState(false);
    const [s3Endpoint, setS3Endpoint] = useState('');
    const [s3Region, setS3Region] = useState('us-east-1');
    const [s3Bucket, setS3Bucket] = useState('');
    const [s3AccessKey, setS3AccessKey] = useState('');
    const [s3SecretKey, setS3SecretKey] = useState('');
    const [s3Prefix, setS3Prefix] = useState('');
    const [s3RetentionCount, setS3RetentionCount] = useState(0);
    const [backupPath, setBackupPath] = useState('D:\\Backups');
    const [smbEnabled, setSmbEnabled] = useState(false);
    const [smbPath, setSmbPath] = useState('');
    const [smbUser, setSmbUser] = useState('');
    const [smbPassword, setSmbPassword] = useState('');
    const [webdavEnabled, setWebdavEnabled] = useState(false);
    const [webdavURL, setWebdavURL] = useState('');
    const [webdavUser, setWebdavUser] = useState('');
    const [webdavPassword, setWebdavPassword] = useState('');
    const [webdavPath, setWebdavPath] = useState('');
    const [swaggerEnabled, setSwaggerEnabled] = useState(false);
    const [storageTab, setStorageTab] = useState<'s3' | 'smb' | 'webdav'>('s3');

    // Schedule state
    const [backupTime, setBackupTime] = useState('03:00');
    const [selectedVMs, setSelectedVMs] = useState<string[]>([]);
    const [destination, setDestination] = useState('D:\\Backups');
    const [editingScheduleId, setEditingScheduleId] = useState<number | null>(null);

    useEffect(() => {
        loadData();
    }, []);

    const loadData = async () => {
        setLoading(true);
        try {
            const s = await GetSettings();
            // setSettings(s);
            setApiKey(s.ApiKey || '');
            setMode(s.Mode || 'standalone');
            setPort(s.ServerPort || '9000');
            setTheme(s.Theme || 'dark');
            setRetentionCount(s.RetentionCount || 3);
            setArchiver(s.Archiver || 'zip');
            setCompressionLevel(s.CompressionLevel ?? 5);
            setTgBotToken(s.TelegramBotToken || '');
            setTgChatID(s.TelegramChatID || '');
            setTgEnabled(s.TelegramEnabled || false);
            setTgOnlyErrors(s.TelegramOnlyErrors || false);
            setS3Enabled(s.S3Enabled || false);
            setS3Endpoint(s.S3Endpoint || '');
            setS3Region(s.S3Region || 'us-east-1');
            setS3Bucket(s.S3Bucket || '');
            setS3AccessKey(s.S3AccessKey || '');
            setS3SecretKey(s.S3SecretKey || '');
            setS3Prefix(s.S3Prefix || '');
            setS3RetentionCount(s.S3RetentionCount || 0);
            setBackupPath(s.BackupPath || 'D:\\Backups');
            setSmbEnabled(s.SMBEnabled || false);
            setSmbPath(s.SMBPath || '');
            setSmbUser(s.SMBUser || '');
            setSmbPassword(s.SMBPassword || '');
            setWebdavEnabled(s.WebDAVEnabled || false);
            setWebdavURL(s.WebDAVURL || '');
            setWebdavUser(s.WebDAVUser || '');
            setWebdavPassword(s.WebDAVPassword || '');
            setWebdavPath(s.WebDAVPath || '');
            setSwaggerEnabled(s.SwaggerEnabled || false);

            const v = await GetVMs();
            setVms(v || []);

            const sch = await GetSchedules();
            setSchedules(sch || []);
        } catch (e) {
            console.error(e);
        } finally {
            setLoading(false);
        }
    };

    const handleSaveSettings = async () => {
        try {
            await SaveSettings(mode, apiKey, port, theme, retentionCount, archiver, compressionLevel, tgBotToken, tgChatID, tgEnabled, tgOnlyErrors, s3Enabled, s3Endpoint, s3Region, s3Bucket, s3AccessKey, s3SecretKey, s3Prefix, s3RetentionCount, backupPath, smbEnabled, smbPath, smbUser, smbPassword, webdavEnabled, webdavURL, webdavUser, webdavPassword, webdavPath, swaggerEnabled);
            setMessage('Настройки сохранены');
            setTimeout(() => setMessage(''), 3000);
        } catch (e: any) {
            setMessage('Ошибка сохранения: ' + (e?.message || e));
            setTimeout(() => setMessage(''), 5000);
        }
    };

    const handleAddSchedule = async () => {
        if (selectedVMs.length === 0) {
            setMessage('Выберите хотя бы одну ВМ');
            return;
        }

        try {
            // Convert time HH:MM to cron "0 MM HH * * *"
            const [hh, mm] = backupTime.split(':');
            const cron = `0 ${parseInt(mm)} ${parseInt(hh)} * * *`;

            if (editingScheduleId) {
                await UpdateSchedule(editingScheduleId, cron, selectedVMs, destination);
                setMessage(`Расписание ID=${editingScheduleId} обновлено! cron=${cron}`);
                setEditingScheduleId(null);
            } else {
                await SetSchedule(cron, selectedVMs, destination);
                setMessage('Расписание добавлено!');
            }
            loadData();
            setSelectedVMs([]);
            setBackupTime('03:00');
            setDestination('D:\\Backups');
        } catch (e: any) {
            setMessage('Ошибка: ' + (e?.message || e));
        }
    };

    const handleEditSchedule = (s: storage.Schedule) => {
        // Parse cron "0 MM HH * * *" back to HH:MM
        const parts = s.CronString.split(' ');
        if (parts.length >= 3) {
            const hh = parts[2].padStart(2, '0');
            const mm = parts[1].padStart(2, '0');
            setBackupTime(`${hh}:${mm}`);
        }
        // Parse VMList JSON
        try {
            const vmList = JSON.parse(s.VMList);
            setSelectedVMs(vmList);
        } catch {
            setSelectedVMs([]);
        }
        setDestination(s.Destination || 'D:\\Backups');
        setEditingScheduleId(s.ID);
    };

    const handleCancelEdit = () => {
        setEditingScheduleId(null);
        setSelectedVMs([]);
        setBackupTime('03:00');
        setDestination('D:\\Backups');
    };

    const handleDeleteSchedule = async (id: number) => {
        try {
            await DeleteSchedule(id);
            loadData();
        } catch (e) {
            console.error(e);
        }
    };

    const toggleVM = (name: string) => {
        if (selectedVMs.includes(name)) {
            setSelectedVMs(selectedVMs.filter(v => v !== name));
        } else {
            setSelectedVMs([...selectedVMs, name]);
        }
    };

    return (
        <div className="settings-container">
            {message && <div className="settings-msg">{message}</div>}
            
            {loading && (
                <div className="log-modal-overlay">
                    <div className="action-spinner"></div>
                </div>
            )}
            
            <div className="settings-section">
                <h3>Общие настройки</h3>
                <div className="form-group">
                    <label>Режим</label>
                    <select value={mode} onChange={e => setMode(e.target.value)}>
                        <option value="standalone">Локальный</option>
                        <option value="remote">Удалённый</option>
                    </select>
                </div>
                <div className="form-group">
                    <label>API ключ</label>
                    <div style={{ display: 'flex', gap: '8px' }}>
                        <input 
                            type="text" 
                            value={apiKey} 
                            onChange={e => setApiKey(e.target.value)} 
                            placeholder="admin123"
                            style={{ flex: 1 }}
                        />
                        <button 
                            className="btn-generate"
                            onClick={() => {
                                const chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789';
                                let key = '';
                                for (let i = 0; i < 32; i++) key += chars.charAt(Math.floor(Math.random() * chars.length));
                                setApiKey(key);
                            }}
                            title="Сгенерировать новый ключ"
                        >
                            🔑 Сгенерировать
                        </button>
                    </div>
                </div>
                <div className="form-group">
                    <label>Архиватор</label>
                    <select value={archiver} onChange={e => setArchiver(e.target.value)}>
                        <option value="zip">ZIP (встроенный)</option>
                        <option value="7z">7-Zip (быстрый, лучшее сжатие)</option>
                        <option value="zstd">Zstandard (быстрый, встроенный)</option>
                    </select>
                </div>
                <div className="form-group">
                    <label>Степень сжатия</label>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
                        <input 
                            type="range" 
                            min={0} 
                            max={9} 
                            value={compressionLevel} 
                            onChange={e => setCompressionLevel(parseInt(e.target.value))}
                            style={{ flex: 1 }}
                        />
                        <span style={{ fontSize: '12px', fontWeight: 700, color: 'var(--primary)', minWidth: '90px' }}>
                            {compressionLevel === 0 ? '0 — Без сжатия' : 
                             compressionLevel <= 2 ? `${compressionLevel} — Быстрое` :
                             compressionLevel <= 5 ? `${compressionLevel} — Нормальное` :
                             compressionLevel <= 7 ? `${compressionLevel} — Высокое` :
                             `${compressionLevel} — Ультра`}
                        </span>
                    </div>
                </div>
                <div className="form-group">
                    <label>Папка бэкапов</label>
                    <input 
                        type="text" 
                        value={backupPath} 
                        onChange={e => setBackupPath(e.target.value)} 
                        placeholder="D:\Backups"
                    />
                </div>
                <div className="form-group">
                    <label>Хранить копий</label>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
                        <input 
                            type="number" 
                            value={retentionCount} 
                            onChange={e => setRetentionCount(parseInt(e.target.value) || 1)} 
                            min={1}
                            max={100}
                            style={{ width: '80px' }}
                        />
                        <span style={{ fontSize: '12px', color: 'var(--text-dim)' }}>последних бэкапов на каждую ВМ</span>
                    </div>
                </div>
                <div className="form-group">
                    <label>Swagger UI</label>
                    <label className="checkbox-label" style={{ cursor: 'pointer' }}>
                        <input type="checkbox" checked={swaggerEnabled} onChange={e => setSwaggerEnabled(e.target.checked)} />
                        <span>{swaggerEnabled ? 'Доступен на /swagger (порт ' + port + ')' : 'Отключен'}</span>
                    </label>
                </div>
                <div className="form-actions">
                    <button className="btn-save" onClick={handleSaveSettings}>
                        Сохранить
                    </button>
                </div>
            </div>

            <div className="settings-section">
                <h3>Telegram уведомления</h3>
                <div className="form-group">
                    <label>Включить</label>
                    <label className="checkbox-label" style={{ cursor: 'pointer' }}>
                        <input type="checkbox" checked={tgEnabled} onChange={e => setTgEnabled(e.target.checked)} />
                        <span>Отправлять уведомления в Telegram</span>
                    </label>
                </div>
                <div className="form-group">
                    <label>Bot Token</label>
                    <input type="text" value={tgBotToken} onChange={e => setTgBotToken(e.target.value)} placeholder="123456:ABC-DEF..." />
                </div>
                <div className="form-group">
                    <label>Chat ID</label>
                    <input type="text" value={tgChatID} onChange={e => setTgChatID(e.target.value)} placeholder="-1001234567890" />
                </div>
                <div className="form-group">
                    <label>Режим</label>
                    <label className="checkbox-label" style={{ cursor: 'pointer' }}>
                        <input type="checkbox" checked={tgOnlyErrors} onChange={e => setTgOnlyErrors(e.target.checked)} />
                        <span>Только ошибки (без успешных бэкапов)</span>
                    </label>
                </div>
                <div className="form-actions" style={{ display: 'flex', gap: '8px' }}>
                    <button className="btn-save" onClick={handleSaveSettings}>
                        Сохранить
                    </button>
                    <button className="btn-save" style={{ background: '#0088cc' }} onClick={async () => {
                        try {
                            await TestTelegram(tgBotToken, tgChatID);
                            setMessage('Тестовое сообщение отправлено!');
                            setTimeout(() => setMessage(''), 3000);
                        } catch (e: any) {
                            setMessage('Ошибка: ' + (e?.message || e));
                            setTimeout(() => setMessage(''), 5000);
                        }
                    }}>
                        🚀 Тест
                    </button>
                </div>
            </div>

            <div className="settings-section">
                <h3>Хранилища</h3>
                <div style={{ display: 'flex', gap: 0, marginBottom: '12px' }}>
                    <button onClick={() => setStorageTab('s3')} style={{ padding: '6px 16px', border: '1px solid #ddd', background: storageTab === 's3' ? 'var(--primary, #16a2a7)' : '#fff', color: storageTab === 's3' ? '#fff' : '#555', fontWeight: 600, fontSize: '12px', cursor: 'pointer', borderRadius: '6px 0 0 6px' }}>S3 {s3Enabled ? '✅' : ''}</button>
                    <button onClick={() => setStorageTab('smb')} style={{ padding: '6px 16px', border: '1px solid #ddd', borderLeft: 'none', background: storageTab === 'smb' ? 'var(--primary, #16a2a7)' : '#fff', color: storageTab === 'smb' ? '#fff' : '#555', fontWeight: 600, fontSize: '12px', cursor: 'pointer' }}>SMB {smbEnabled ? '✅' : ''}</button>
                    <button onClick={() => setStorageTab('webdav')} style={{ padding: '6px 16px', border: '1px solid #ddd', borderLeft: 'none', background: storageTab === 'webdav' ? 'var(--primary, #16a2a7)' : '#fff', color: storageTab === 'webdav' ? '#fff' : '#555', fontWeight: 600, fontSize: '12px', cursor: 'pointer', borderRadius: '0 6px 6px 0' }}>WebDAV {webdavEnabled ? '✅' : ''}</button>
                </div>
                {storageTab === 's3' && (<>
                <div className="form-group">
                    <label>Включить</label>
                    <label className="checkbox-label" style={{ cursor: 'pointer' }}>
                        <input type="checkbox" checked={s3Enabled} onChange={e => setS3Enabled(e.target.checked)} />
                        <span>Копировать бэкапы на S3 хранилище</span>
                    </label>
                </div>
                <div className="form-group">
                    <label>Endpoint</label>
                    <input type="text" value={s3Endpoint} onChange={e => setS3Endpoint(e.target.value)} placeholder="https://s3.amazonaws.com" />
                </div>
                <div className="form-group">
                    <label>Region</label>
                    <input type="text" value={s3Region} onChange={e => setS3Region(e.target.value)} placeholder="us-east-1" />
                </div>
                <div className="form-group">
                    <label>Bucket</label>
                    <input type="text" value={s3Bucket} onChange={e => setS3Bucket(e.target.value)} placeholder="my-backups" />
                </div>
                <div className="form-group">
                    <label>Access Key</label>
                    <input type="text" value={s3AccessKey} onChange={e => setS3AccessKey(e.target.value)} placeholder="AKIAIOSFODNN7EXAMPLE" />
                </div>
                <div className="form-group">
                    <label>Secret Key</label>
                    <input type="password" value={s3SecretKey} onChange={e => setS3SecretKey(e.target.value)} placeholder="wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY" />
                </div>
                <div className="form-group">
                    <label>Prefix (папка)</label>
                    <input type="text" value={s3Prefix} onChange={e => setS3Prefix(e.target.value)} placeholder="backups/hyperv" />
                </div>
                <div className="form-group">
                    <label>Хранить копий на S3</label>
                    <input type="number" min="0" value={s3RetentionCount} onChange={e => setS3RetentionCount(parseInt(e.target.value) || 0)} placeholder="0 = без ограничений" />
                    <small style={{ color: '#888', fontSize: '0.8em' }}>0 = без ограничений, иначе — макс. архивов на ВМ</small>
                </div>
                <div className="form-actions" style={{ display: 'flex', gap: '8px' }}>
                    <button className="btn-save" onClick={handleSaveSettings}>Сохранить</button>
                    {s3Enabled && s3Endpoint && (
                    <button className="btn-save" style={{ background: '#f59e0b' }} onClick={async () => {
                        try {
                            await TestS3(s3Endpoint, s3Region, s3Bucket, s3AccessKey, s3SecretKey, s3Prefix);
                            setMessage('S3 подключение успешно!');
                            setTimeout(() => setMessage(''), 3000);
                        } catch (e: any) {
                            setMessage('S3 ошибка: ' + (e?.message || e));
                            setTimeout(() => setMessage(''), 5000);
                        }
                    }}>
                        🔗 Тест S3
                    </button>
                    )}
                </div>
                </>)}
                {storageTab === 'smb' && (<>
                <div className="form-group">
                    <label>Включить</label>
                    <label className="checkbox-label" style={{ cursor: 'pointer' }}>
                        <input type="checkbox" checked={smbEnabled} onChange={e => setSmbEnabled(e.target.checked)} />
                        <span>Копировать бэкапы на сетевую шару</span>
                    </label>
                </div>
                <div className="form-group">
                    <label>UNC путь</label>
                    <input type="text" value={smbPath} onChange={e => setSmbPath(e.target.value)} placeholder="\\\\192.168.1.100\\backups" />
                </div>
                <div className="form-group">
                    <label>Пользователь</label>
                    <input type="text" value={smbUser} onChange={e => setSmbUser(e.target.value)} placeholder="DOMAIN\\user (необязательно)" />
                </div>
                <div className="form-group">
                    <label>Пароль</label>
                    <input type="password" value={smbPassword} onChange={e => setSmbPassword(e.target.value)} placeholder="Пароль (необязательно)" />
                </div>
                <div className="form-actions" style={{ display: 'flex', gap: '8px' }}>
                    <button className="btn-save" onClick={handleSaveSettings}>Сохранить</button>
                    {smbEnabled && smbPath && (
                    <button className="btn-save" style={{ background: '#f59e0b' }} onClick={async () => {
                        try {
                            await TestSMB(smbPath, smbUser, smbPassword);
                            setMessage('SMB шара доступна!');
                            setTimeout(() => setMessage(''), 3000);
                        } catch (e: any) {
                            setMessage('SMB ошибка: ' + (e?.message || e));
                            setTimeout(() => setMessage(''), 5000);
                        }
                    }}>
                        🔗 Тест SMB
                    </button>
                    )}
                </div>
                </>)}
                {storageTab === 'webdav' && (<>
                <small style={{ color: '#888', display: 'block', marginBottom: '12px' }}>Яндекс.Диск, Nextcloud, ownCloud и другие WebDAV-совместимые сервисы</small>
                <div className="form-group">
                    <label>Включить</label>
                    <label className="checkbox-label" style={{ cursor: 'pointer' }}>
                        <input type="checkbox" checked={webdavEnabled} onChange={e => setWebdavEnabled(e.target.checked)} />
                        <span>Копировать бэкапы на WebDAV</span>
                    </label>
                </div>
                <div className="form-group">
                    <label>URL сервера</label>
                    <input type="text" value={webdavURL} onChange={e => setWebdavURL(e.target.value)} placeholder="https://webdav.yandex.ru" />
                    <small style={{ color: '#888', fontSize: '0.8em' }}>Яндекс.Диск: https://webdav.yandex.ru &bull; Nextcloud: https://cloud.example.com/remote.php/dav/files/USER</small>
                </div>
                <div className="form-group">
                    <label>Пользователь</label>
                    <input type="text" value={webdavUser} onChange={e => setWebdavUser(e.target.value)} placeholder="user@yandex.ru" />
                </div>
                <div className="form-group">
                    <label>Пароль / App-пароль</label>
                    <input type="password" value={webdavPassword} onChange={e => setWebdavPassword(e.target.value)} placeholder="Пароль приложения" />
                </div>
                <div className="form-group">
                    <label>Папка на сервере</label>
                    <input type="text" value={webdavPath} onChange={e => setWebdavPath(e.target.value)} placeholder="/backups" />
                </div>
                <div className="form-actions" style={{ display: 'flex', gap: '8px' }}>
                    <button className="btn-save" onClick={handleSaveSettings}>Сохранить</button>
                    {webdavEnabled && webdavURL && (
                    <button className="btn-save" style={{ background: '#f59e0b' }} onClick={async () => {
                        try {
                            await TestWebDAV(webdavURL, webdavUser, webdavPassword);
                            setMessage('WebDAV подключение успешно!');
                            setTimeout(() => setMessage(''), 3000);
                        } catch (e: any) {
                            setMessage('WebDAV ошибка: ' + (e?.message || e));
                            setTimeout(() => setMessage(''), 5000);
                        }
                    }}>
                        🔗 Тест WebDAV
                    </button>
                    )}
                </div>
                </>)}
            </div>

            <div className="settings-section">
                <h3>Планировщик бэкапов</h3>

                <div className="schedule-form">
                    <div className="form-grid">
                        <div className="form-group">
                            <label>Время</label>
                            <input type="time" value={backupTime} onChange={e => setBackupTime(e.target.value)} />
                        </div>

                        <div className="form-group">
                            <label>Путь хранилища</label>
                            <input 
                                type="text" 
                                value={destination} 
                                onChange={e => setDestination(e.target.value)} 
                                placeholder="D:\Backups"
                            />
                        </div>
                    </div>

                    <div className="form-group form-stack">
                        <label>Защищаемые машины</label>
                        <div className="vm-checklist">
                            {vms.map(vm => (
                                <label key={vm.name} className="checkbox-label">
                                    <input
                                        type="checkbox"
                                        checked={selectedVMs.includes(vm.name)}
                                        onChange={() => toggleVM(vm.name)}
                                    />
                                    <span>{vm.name}</span>
                                </label>
                            ))}
                        </div>
                    </div>

                    <div className="form-actions" style={{ display: 'flex', gap: '8px' }}>
                        <button className="btn-save" onClick={handleAddSchedule}>
                            {editingScheduleId ? 'Сохранить изменения' : 'Создать расписание'}
                        </button>
                        {editingScheduleId && (
                            <button className="btn-save" style={{ background: '#6b7280' }} onClick={handleCancelEdit}>
                                Отмена
                            </button>
                        )}
                    </div>
                </div>

                <div className="active-schedules">
                    <h4>Активные расписания</h4>
                    <div className="schedule-list">
                        {schedules.map(s => {
                            // Parse cron to readable time
                            const cronParts = s.CronString.split(' ');
                            const timeStr = cronParts.length >= 3 ? `${cronParts[2].padStart(2,'0')}:${cronParts[1].padStart(2,'0')}` : s.CronString;
                            const vmNames = s.VMList.replace(/[\[\]"]/g, '').split(',').map((v: string) => v.trim()).filter(Boolean);
                            const isEditing = editingScheduleId === s.ID;
                            return (
                                <div key={s.ID} className="schedule-item" style={isEditing ? { border: '1px solid #3b82f6', background: 'rgba(59,130,246,0.08)' } : {}}>
                                    <span className="cron-tag" title={s.CronString}>{timeStr}</span>
                                    <span className="dest-tag">{s.Destination}</span>
                                    <div className="vms-tag" title={vmNames.join(', ')}>
                                        {vmNames.length} VMs
                                    </div>
                                    <button className="card-icon-btn" onClick={() => handleEditSchedule(s)} title="Редактировать">
                                        ✏
                                    </button>
                                    <button className="card-icon-btn" onClick={() => handleDeleteSchedule(s.ID)} title="Удалить">
                                        ×
                                    </button>
                                </div>
                            );
                        })}
                        {schedules.length === 0 && (
                            <div className="empty-state" style={{ padding: '24px 0' }}>
                                Нет активных расписаний.
                            </div>
                        )}
                    </div>
                </div>
            </div>
        </div>
    );
}
