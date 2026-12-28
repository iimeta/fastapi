package dao

import (
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"github.com/iimeta/fastapi/v2/utility/db"
)

var SandAsset = NewSandAssetDao()

type SandAssetDao struct {
	*MongoDB[entity.SandAsset]
}

func NewSandAssetDao(database ...string) *SandAssetDao {

	if len(database) == 0 {
		database = append(database, db.DefaultDatabase)
	}

	return &SandAssetDao{
		MongoDB: NewMongoDB[entity.SandAsset](database[0], SAND_ASSET),
	}
}
