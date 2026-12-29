package common

// VideoFile 转存的视频结果文件
type VideoFile struct {
	SourceUrl string `bson:"source_url,omitempty"` // 上游文件地址
	Url       string `bson:"url,omitempty"`        // 转存后的访问地址
	FilePath  string `bson:"file_path,omitempty"`  // 转存后的文件路径
}
