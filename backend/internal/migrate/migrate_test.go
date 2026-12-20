package migrate

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/authz"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{SkipDefaultTransaction: true})
	require.NoError(t, err)
	return db, mock
}

// Tên bước là khoá trong schema_migrations: trùng tên thì bước sau không bao giờ chạy.
func TestTenBuocKhongTrung(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range migrations {
		assert.False(t, seen[m.name], "trùng tên %s", m.name)
		seen[m.name] = true
	}
	for _, g := range grants {
		assert.False(t, seen[g.name], "trùng tên %s", g.name)
		seen[g.name] = true
	}
}

// Mã gõ sai trong grants thì câu INSERT … SELECT chạy êm mà không cấp gì.
func TestMaTrongGrantsCoTrongDanhMuc(t *testing.T) {
	for _, g := range grants {
		for role, codes := range g.roles {
			for _, c := range codes {
				assert.True(t, authz.Has(c), "%s cấp cho %s mã %q không có trong danh mục", g.name, role, c)
			}
		}
	}
}

func TestCapQuyenMotLan(t *testing.T) {
	db, mock := newMockDB(t)
	list := []grant{
		{name: "da_lam", roles: map[string][]string{"staff": {"upload.file"}}},
		{name: "moi", roles: map[string][]string{"staff": {"upload.file", "orders.view"}}},
	}

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO role_permissions .*WHERE r\.name = \$1 AND p\.code IN \(\$2,\$3\)\s+ON CONFLICT DO NOTHING`).
		WithArgs("staff", "upload.file", "orders.view").WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec(`INSERT INTO schema_migrations`).WithArgs("moi").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	require.NoError(t, capQuyenMotLan(db, map[string]bool{"da_lam": true}, list))
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Cấp hỏng thì không được ghi là đã làm: lần khởi động sau phải thử lại.
func TestCapQuyenHong_KhongGhiDaLam(t *testing.T) {
	db, mock := newMockDB(t)
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO role_permissions`).WillReturnError(errors.New("mất kết nối"))
	mock.ExpectRollback()

	err := capQuyenMotLan(db, map[string]bool{}, []grant{{name: "moi", roles: map[string][]string{"staff": {"upload.file"}}}})
	assert.ErrorContains(t, err, "moi: mất kết nối")
	assert.NoError(t, mock.ExpectationsWereMet())
}
