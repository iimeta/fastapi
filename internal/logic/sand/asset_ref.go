package sand

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"

	ssand "github.com/iimeta/fastapi-sdk/v2/sand"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/utility/util"
)

const assetUrlPrefix = "asset://"

var assetIdRegexp = regexp.MustCompile(`^[1-9]\d{0,18}$`)

// 素材属于上游账号, 请求中的素材号必须是网关返回的素材号, 由 find 检查归属并换成上游素材号, 其余内容逐字节保留.
// 返回上游素材号到网关素材号的对应关系, 用于替换上游错误中的素材号
func replaceAssets(path string, body []byte, find func(assetId string) (upstreamId string, err error)) (result []byte, mask map[string]string, err error) {

	mask = make(map[string]string)

	replace := func(assetId string) string {

		if err != nil {
			return assetId
		}

		if !assetIdRegexp.MatchString(assetId) {
			err = newAssetInvalid(path, "Invalid asset reference: must be a positive decimal string or asset://<id>.")
			return assetId
		}

		var upstreamId string
		if upstreamId, err = find(assetId); err != nil {
			return assetId
		}

		mask[upstreamId] = assetId

		return upstreamId
	}

	// 上游是否区分大小写、是否忽略空白没有说明, 按最宽松的情况检查, 避免绕过归属检查
	result, _, parseErr := common.RewriteJsonStrings(body, func(depth int, key, value string) (string, bool) {

		if strings.EqualFold(key, "assetId") {
			return replace(value), true
		}

		if strings.EqualFold(key, "url") && strings.HasPrefix(strings.ToLower(strings.TrimSpace(value)), "asset:") {
			return assetUrlPrefix + replace(strings.TrimPrefix(value, assetUrlPrefix)), true
		}

		return "", false
	})

	if err == nil && (parseErr != nil || hasNonStringAsset(util.ConvToMap(body))) {
		err = newAssetInvalid(path, "Invalid asset reference: must be a positive decimal string or asset://<id>.")
	}

	if err != nil {
		return nil, nil, err
	}

	return result, mask, nil
}

// 素材号只能是字符串
func hasNonStringAsset(value any) bool {

	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if _, ok := item.(string); !ok && item != nil && strings.EqualFold(key, "assetId") || hasNonStringAsset(item) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if hasNonStringAsset(item) {
				return true
			}
		}
	}

	return false
}

func newAssetInvalid(path, message string) error {

	if path == ssand.NATIVE_PATH {
		return &common.VideoNativeError{Status: http.StatusBadRequest, Code: "invalid_parameter", Message: message, Details: map[string]any{"parts": "invalid asset reference"}}
	}

	return &common.VideoNativeError{Status: http.StatusBadRequest, Code: "InvalidParameter", Message: message, Param: "content"}
}

func newAssetNotFound(path, assetId string) error {

	message := "Asset " + strconv.Quote(assetId) + " not found."

	if path == ssand.NATIVE_PATH {
		return &common.VideoNativeError{Status: http.StatusNotFound, Code: "asset_not_found", Message: message}
	}

	return &common.VideoNativeError{Status: http.StatusNotFound, Code: "AssetNotFound", Message: message}
}
