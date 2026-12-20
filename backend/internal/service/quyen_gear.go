package service

import (
	"github.com/vnet/core/internal/model"
	"gorm.io/gorm"
)

// donCuaGear: đơn này là tiền thuê hay tiền đền của một lượt thuê gear.
func donCuaGear(db *gorm.DB, orderID string) (bool, error) {
	var n int64
	err := db.Model(&model.GearRental{}).
		Where("handover_order_id = ? OR return_order_id = ?", orderID, orderID).Count(&n).Error
	return n > 0, err
}
