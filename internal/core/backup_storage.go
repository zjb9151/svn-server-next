package core

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"gorm.io/gorm"

	"github.com/zjb9151/svn-server-next/internal/backupstore"
	"github.com/zjb9151/svn-server-next/internal/config"
	"github.com/zjb9151/svn-server-next/internal/model"
)

// BackupStorageView is one backup destination returned to the Web UI.
type BackupStorageView struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	IsDefault   bool   `json:"is_default"`
	Protocol    string `json:"protocol"`
	Path        string `json:"path"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Share       string `json:"share"`
	Domain      string `json:"domain"`
	Username    string `json:"username"`
	HasPassword bool   `json:"has_password"`
	InsecureTLS bool   `json:"insecure_tls"`
	Display     string `json:"display"`
}

// BackupStorageInput is the destination submitted from the Web UI.
type BackupStorageInput struct {
	Name        string `json:"name"`
	IsDefault   bool   `json:"is_default"`
	Protocol    string `json:"protocol"`
	Path        string `json:"path"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Share       string `json:"share"`
	Domain      string `json:"domain"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	InsecureTLS bool   `json:"insecure_tls"`
}

func (in BackupStorageInput) dest() backupstore.Dest {
	return backupstore.Dest{
		Protocol: in.Protocol, Path: in.Path, Host: in.Host, Port: in.Port,
		Share: in.Share, Domain: in.Domain, Username: in.Username, Password: in.Password,
		InsecureTLS: in.InsecureTLS,
	}
}

func (a *App) ensureDefaultBackupStorage() (model.SysBackupStorage, error) {
	var rows []model.SysBackupStorage
	if err := a.DB.Order("id asc").Find(&rows).Error; err != nil {
		return model.SysBackupStorage{}, err
	}
	if len(rows) == 0 {
		row := model.SysBackupStorage{
			Name: "默认路径", IsDefault: true, Protocol: backupstore.ProtocolLocal, Path: a.Cfg.Get().Storage.BackupDir,
		}
		if err := a.DB.Create(&row).Error; err != nil {
			return model.SysBackupStorage{}, err
		}
		return row, nil
	}
	var def *model.SysBackupStorage
	for i := range rows {
		if rows[i].Name == "" {
			if rows[i].IsDefault || len(rows) == 1 {
				rows[i].Name = "默认路径"
			} else {
				rows[i].Name = storageName(rows[i])
			}
			_ = a.DB.Model(&rows[i]).Update("name", rows[i].Name).Error
		}
		if rows[i].IsDefault {
			def = &rows[i]
		}
	}
	if def != nil {
		return *def, nil
	}
	rows[0].IsDefault = true
	if rows[0].Name == "" {
		rows[0].Name = "默认路径"
	}
	if err := a.DB.Save(&rows[0]).Error; err != nil {
		return model.SysBackupStorage{}, err
	}
	return rows[0], nil
}

func storageName(row model.SysBackupStorage) string {
	if strings.TrimSpace(row.Name) != "" {
		return strings.TrimSpace(row.Name)
	}
	d, err := backupstore.Normalize(backupstore.Dest{
		Protocol: row.Protocol, Path: row.Path, Host: row.Host, Port: row.Port, Share: row.Share,
	})
	if err == nil {
		return backupstore.Display(d)
	}
	if row.Path != "" {
		return row.Path
	}
	return "备份路径"
}

func (a *App) backupDest(row model.SysBackupStorage, password string) (backupstore.Dest, error) {
	d := backupstore.Dest{
		Protocol: row.Protocol, Path: row.Path, Host: row.Host, Port: row.Port,
		Share: row.Share, Domain: row.Domain, Username: row.Username, Password: password,
		InsecureTLS: row.InsecureTLS,
	}
	return backupstore.Normalize(d)
}

func (a *App) decryptStoragePassword(row model.SysBackupStorage) (string, error) {
	if row.PasswordEnc == "" || a.Box == nil {
		return "", nil
	}
	password, err := a.Box.Decrypt(row.PasswordEnc)
	if err != nil {
		return "", fmt.Errorf("读取备份路径密码失败: %w", err)
	}
	return password, nil
}

func (a *App) loadBackupStorage(id uint) (model.SysBackupStorage, error) {
	var row model.SysBackupStorage
	if err := a.DB.First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return row, errors.New("备份路径不存在或已被删除")
		}
		return row, err
	}
	return row, nil
}

func (a *App) destOfStorage(id uint) (backupstore.Dest, model.SysBackupStorage, error) {
	if id == 0 {
		row, err := a.ensureDefaultBackupStorage()
		if err != nil {
			return backupstore.Dest{}, row, err
		}
		id = row.ID
	}
	row, err := a.loadBackupStorage(id)
	if err != nil {
		return backupstore.Dest{}, row, err
	}
	password, err := a.decryptStoragePassword(row)
	if err != nil {
		return backupstore.Dest{}, row, err
	}
	d, err := a.backupDest(row, password)
	return d, row, err
}

func (a *App) openBackupStore(id uint) (backupstore.Store, backupstore.Dest, model.SysBackupStorage, error) {
	d, row, err := a.destOfStorage(id)
	if err != nil {
		return nil, backupstore.Dest{}, row, err
	}
	st, err := backupstore.Open(d)
	if err != nil {
		return nil, d, row, err
	}
	return st, d, row, nil
}

func (a *App) storageView(row model.SysBackupStorage) BackupStorageView {
	d, err := a.backupDest(row, "")
	display := row.Path
	if err == nil {
		display = backupstore.Display(d)
	}
	name := row.Name
	if name == "" {
		name = display
	}
	return BackupStorageView{
		ID: row.ID, Name: name, IsDefault: row.IsDefault,
		Protocol: row.Protocol, Path: row.Path, Host: row.Host, Port: row.Port, Share: row.Share,
		Domain: row.Domain, Username: row.Username, HasPassword: row.PasswordEnc != "",
		InsecureTLS: row.InsecureTLS, Display: display,
	}
}

func (a *App) ListBackupStorages() ([]BackupStorageView, uint, error) {
	def, err := a.ensureDefaultBackupStorage()
	if err != nil {
		return nil, 0, err
	}
	var rows []model.SysBackupStorage
	if err := a.DB.Order("is_default desc, id asc").Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	list := make([]BackupStorageView, 0, len(rows))
	for _, row := range rows {
		list = append(list, a.storageView(row))
	}
	return list, def.ID, nil
}

func (a *App) GetBackupStorage() (*BackupStorageView, error) {
	row, err := a.ensureDefaultBackupStorage()
	if err != nil {
		return nil, err
	}
	view := a.storageView(row)
	return &view, nil
}

func (a *App) resolveStorageInput(in BackupStorageInput, existing *model.SysBackupStorage) (backupstore.Dest, string, error) {
	password := strings.TrimSpace(in.Password)
	if password == "" && existing != nil && existing.PasswordEnc != "" {
		var err error
		password, err = a.decryptStoragePassword(*existing)
		if err != nil {
			return backupstore.Dest{}, "", errors.New("读取已保存的备份路径密码失败")
		}
	}
	in.Password = password
	d, err := backupstore.Normalize(in.dest())
	if err != nil {
		return backupstore.Dest{}, "", err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = backupstore.Display(d)
	}
	return d, name, nil
}

func (a *App) persistStorage(row *model.SysBackupStorage, d backupstore.Dest, name string) error {
	enc := ""
	if d.Password != "" {
		if a.Box == nil {
			return errors.New("无法保存备份路径密码")
		}
		var err error
		enc, err = a.Box.Encrypt(d.Password)
		if err != nil {
			return err
		}
	}
	row.Name = name
	row.Protocol, row.Path, row.Host, row.Port = d.Protocol, d.Path, d.Host, d.Port
	row.Share, row.Domain, row.Username = d.Share, d.Domain, d.Username
	row.PasswordEnc, row.InsecureTLS = enc, d.InsecureTLS
	return a.DB.Save(row).Error
}

func (a *App) testDest(d backupstore.Dest) error {
	st, err := backupstore.Open(d)
	if err != nil {
		return err
	}
	testErr := st.Test()
	_ = st.Close()
	if testErr != nil {
		return fmt.Errorf("备份路径不可用: %w", testErr)
	}
	return nil
}

func (a *App) CreateBackupStorage(in BackupStorageInput, act Actor) (*BackupStorageView, error) {
	if _, err := a.ensureDefaultBackupStorage(); err != nil {
		return nil, err
	}
	d, name, err := a.resolveStorageInput(in, nil)
	if err != nil {
		return nil, err
	}
	if err := a.testDest(d); err != nil {
		return nil, err
	}
	row := model.SysBackupStorage{}
	if err := a.persistStorage(&row, d, name); err != nil {
		return nil, err
	}
	if in.IsDefault {
		if err := a.markDefaultStorage(row.ID); err != nil {
			return nil, err
		}
		row.IsDefault = true
	}
	a.Audit(act, "backup", "storage", name, "添加备份路径 "+backupstore.Display(d), true)
	view := a.storageView(row)
	return &view, nil
}

func (a *App) UpdateBackupStorage(id uint, in BackupStorageInput, act Actor) (*BackupStorageView, error) {
	row, err := a.loadBackupStorage(id)
	if err != nil {
		return nil, err
	}
	d, name, err := a.resolveStorageInput(in, &row)
	if err != nil {
		return nil, err
	}
	if err := a.testDest(d); err != nil {
		return nil, err
	}
	if err := a.persistStorage(&row, d, name); err != nil {
		return nil, err
	}
	if row.IsDefault && d.Protocol == backupstore.ProtocolLocal {
		_ = a.syncLocalBackupDir(d.Path)
	}
	a.Audit(act, "backup", "storage", name, "更新备份路径 "+backupstore.Display(d), true)
	view := a.storageView(row)
	return &view, nil
}

// SaveBackupStorage updates the default destination. Kept for tests and settings sync.
func (a *App) SaveBackupStorage(in BackupStorageInput, act Actor) (*BackupStorageView, error) {
	row, err := a.ensureDefaultBackupStorage()
	if err != nil {
		return nil, err
	}
	if in.Name == "" {
		in.Name = row.Name
	}
	return a.UpdateBackupStorage(row.ID, in, act)
}

func (a *App) TestBackupStorage(in BackupStorageInput) error {
	var existing *model.SysBackupStorage
	d, _, err := a.resolveStorageInput(in, existing)
	if err != nil {
		return err
	}
	if err := a.testDest(d); err != nil {
		return fmt.Errorf("备份路径测试失败: %w", err)
	}
	return nil
}

func (a *App) TestBackupStorageByID(id uint, in BackupStorageInput) error {
	row, err := a.loadBackupStorage(id)
	if err != nil {
		return err
	}
	d, _, err := a.resolveStorageInput(in, &row)
	if err != nil {
		return err
	}
	if err := a.testDest(d); err != nil {
		return fmt.Errorf("备份路径测试失败: %w", err)
	}
	return nil
}

func (a *App) markDefaultStorage(id uint) error {
	return a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.SysBackupStorage{}).Where("is_default = ?", true).Update("is_default", false).Error; err != nil {
			return err
		}
		return tx.Model(&model.SysBackupStorage{}).Where("id = ?", id).Update("is_default", true).Error
	})
}

func (a *App) SetDefaultBackupStorage(id uint, act Actor) (*BackupStorageView, error) {
	row, err := a.loadBackupStorage(id)
	if err != nil {
		return nil, err
	}
	if err := a.markDefaultStorage(id); err != nil {
		return nil, err
	}
	row.IsDefault = true
	if row.Protocol == backupstore.ProtocolLocal {
		_ = a.syncLocalBackupDir(row.Path)
	}
	a.Audit(act, "backup", "storage", row.Name, "设为默认备份路径", true)
	view := a.storageView(row)
	return &view, nil
}

func (a *App) DeleteBackupStorage(id uint, act Actor) error {
	row, err := a.loadBackupStorage(id)
	if err != nil {
		return err
	}
	if row.IsDefault {
		return errors.New("默认备份路径不允许删除")
	}
	if err := a.DB.Delete(&row).Error; err != nil {
		return err
	}
	a.stopTasksForMissingStorage(id, row.Name)
	a.Audit(act, "backup", "storage", row.Name, "删除备份路径", true)
	return nil
}

func (a *App) stopTasksForMissingStorage(storageID uint, name string) {
	var tasks []model.SvnBackupTask
	a.DB.Where("storage_id = ?", storageID).Find(&tasks)
	for _, t := range tasks {
		a.stopBackupTask(t.RepoID, fmt.Sprintf("备份路径「%s」已被删除", name))
	}
}

func (a *App) stopBackupTask(repoID uint, reason string) {
	var t model.SvnBackupTask
	if a.DB.Where("repo_id = ?", repoID).First(&t).Error != nil {
		return
	}
	if t.Enabled {
		t.Enabled = false
		_ = a.DB.Save(&t).Error
	}
	a.Unschedule(repoID)
	repoName := fmt.Sprintf("#%d", repoID)
	if r, err := a.GetRepo(repoID); err == nil {
		repoName = r.Name
	}
	msg := fmt.Sprintf("仓库 %s 备份已停止: %s", repoName, reason)
	a.Alert("error", "backup", msg)
	a.Audit(System, "backup", "task", repoName, msg, false)
}

func (a *App) repoBackupStorageID(repoID uint) (uint, error) {
	def, err := a.ensureDefaultBackupStorage()
	if err != nil {
		return 0, err
	}
	var t model.SvnBackupTask
	if a.DB.Where("repo_id = ?", repoID).First(&t).Error != nil || t.StorageID == 0 {
		return def.ID, nil
	}
	if _, err := a.loadBackupStorage(t.StorageID); err != nil {
		return 0, err
	}
	return t.StorageID, nil
}

func (a *App) syncLocalBackupDir(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	_, err := a.Cfg.Update(func(c *config.Config) {
		c.Storage.BackupDir = path
	})
	return err
}

// SyncBackupStorageFromConfig updates the default local destination when 系统设置 saves backup_dir.
func (a *App) SyncBackupStorageFromConfig() error {
	row, err := a.ensureDefaultBackupStorage()
	if err != nil {
		return err
	}
	if row.Protocol != "" && row.Protocol != backupstore.ProtocolLocal {
		return nil
	}
	path := a.Cfg.Get().Storage.BackupDir
	row.Protocol = backupstore.ProtocolLocal
	row.Path = path
	row.Host, row.Share, row.Port = "", "", 0
	if row.Name == "" {
		row.Name = "默认路径"
	}
	row.IsDefault = true
	return a.DB.Save(&row).Error
}

func (a *App) credsForLocator(locator string, storageID uint) (backupstore.Dest, error) {
	if backupstore.IsLocal(locator) {
		return backupstore.Dest{Protocol: backupstore.ProtocolLocal}, nil
	}
	if storageID != 0 {
		if d, _, err := a.destOfStorage(storageID); err == nil {
			return d, nil
		}
	}
	var rows []model.SysBackupStorage
	_ = a.DB.Find(&rows).Error
	host := locatorHost(locator)
	for _, row := range rows {
		if host != "" && !strings.EqualFold(row.Host, host) && row.Protocol != backupstore.ProtocolWebDAV {
			continue
		}
		d, _, err := a.destOfStorage(row.ID)
		if err == nil {
			return d, nil
		}
	}
	d, _, err := a.destOfStorage(0)
	return d, err
}

func locatorHost(locator string) string {
	u, err := url.Parse(locator)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func (a *App) openStoreFor(locator string, storageID uint) (backupstore.Store, error) {
	d, err := a.credsForLocator(locator, storageID)
	if err != nil && !backupstore.IsLocal(locator) {
		return nil, err
	}
	return backupstore.OpenLocator(locator, d)
}

func (a *App) statBackupFile(locator string, storageID uint) (int64, error) {
	st, err := a.openStoreFor(locator, storageID)
	if err != nil {
		return 0, err
	}
	defer st.Close()
	return st.Stat(locator)
}

func (a *App) openBackupFile(locator string, storageID uint) (io.ReadCloser, int64, error) {
	st, err := a.openStoreFor(locator, storageID)
	if err != nil {
		return nil, 0, err
	}
	size, statErr := st.Stat(locator)
	rc, err := st.Open(locator)
	if err != nil {
		_ = st.Close()
		return nil, 0, err
	}
	if statErr != nil {
		size = -1
	}
	return &storeFile{ReadCloser: rc, store: st}, size, nil
}

func (a *App) removeBackupFile(locator string, storageID uint) error {
	if strings.TrimSpace(locator) == "" {
		return nil
	}
	st, err := a.openStoreFor(locator, storageID)
	if err != nil {
		if backupstore.IsLocal(locator) {
			err := os.Remove(locator)
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		return err
	}
	defer st.Close()
	return st.Remove(locator)
}

type storeFile struct {
	io.ReadCloser
	store backupstore.Store
}

func (f *storeFile) Close() error {
	err := f.ReadCloser.Close()
	_ = f.store.Close()
	return err
}

func backupBaseName(locator string) string {
	return backupstore.BaseName(locator)
}

// BackupFileName returns the download/list name of a backup locator.
func BackupFileName(locator string) string {
	return backupBaseName(locator)
}

// OpenBackupFile opens a stored dump for download.
func (a *App) OpenBackupFile(locator string, storageID uint) (io.ReadCloser, int64, error) {
	return a.openBackupFile(locator, storageID)
}
