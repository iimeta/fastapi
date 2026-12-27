package model

// TypeSafe Models接口响应参数
type TypeSafeModelsRes struct {
	Models []TypeSafeModel `json:"models"`
}

type TypeSafeModel struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ReleaseDate string `json:"release_date"`
}
