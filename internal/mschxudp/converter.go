package mschxudp

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/arbaleast/msp-dict/internal/format"
)

// CommonPinyin returns a copy of high-frequency characters and phrases for offline Rime->MSP conversion.
func CommonPinyin() map[string]string {
	out := make(map[string]string, len(commonPinyin))
	for k, v := range commonPinyin {
		out[k] = v
	}
	return out
}

// CommonPinyinOf looks up one key without exposing the shared table.
func CommonPinyinOf(key string) (string, bool) {
	v, ok := commonPinyin[key]
	return v, ok
}

var commonPinyin = map[string]string{
	"〇": "ling", "一": "yi", "二": "er", "三": "san", "四": "si",
	"五": "wu", "六": "liu", "七": "qi", "八": "ba", "九": "jiu",
	"十": "shi", "百": "bai", "千": "qian", "万": "wan", "亿": "yi",
	"零": "ling",
	"的": "de", "了": "le", "是": "shi", "我": "wo", "不": "bu",
	"人": "ren", "在": "zai", "他": "ta", "有": "you", "这": "zhe",
	"中": "zhong", "大": "da", "来": "lai", "上": "shang", "国": "guo",
	"个": "ge", "到": "dao", "说": "shuo", "们": "men", "为": "wei",
	"子": "zi", "和": "he", "你": "ni", "地": "di", "出": "chu",
	"会": "hui", "时": "shi", "要": "yao", "也": "ye", "生": "sheng",
	"以": "yi", "发": "fa", "可": "ke", "下": "xia", "过": "guo",
	"对": "dui", "能": "neng", "年": "nian", "得": "de", "看": "kan",
	"天": "tian", "如": "ru", "于": "yu", "之": "zhi",
	"其": "qi", "所": "suo", "者": "zhe", "自": "zi", "已": "yi",
	"我们": "women", "他们": "tamen", "自己": "ziji", "什么": "shenme",
	"没有": "meiyou", "可以": "keyi", "知道": "zhidao", "一个": "yige",
	"这个": "zhege", "那个": "nage", "怎么": "zenme", "因为": "yinwei",
	"所以": "suoyi", "但是": "danshi", "如果": "ruguo", "虽然": "suiran",
	"中国": "zhongguo", "北京": "beijing", "上海": "shanghai",
	"深圳": "shenzhen", "广州": "guangzhou", "杭州": "hangzhou",
	"成都": "chengdu", "武汉": "wuhan", "南京": "nanjing",
	"重庆": "chongqing", "西安": "xian", "天津": "tianjin",
	"世界": "shijie", "国家": "guojia", "公司": "gongsi",
	"人民": "renmin", "政府": "zhengfu", "社会": "shehui",
	"经济": "jingji", "文化": "wenhua", "教育": "jiaoyu",
	"科技": "keji", "发展": "fazhan", "建设": "jianshe",
	"服务": "fuwu", "管理": "guanli", "系统": "xitong",
	"数据": "shuju", "信息": "xinxi", "网络": "wangluo",
	"安全": "anquan", "研究": "yanjiu", "开发": "kaifa",
	"设计": "sheji", "工程": "gongcheng", "项目": "xiangmu",
	"产品": "chanpin", "用户": "yonghu", "市场": "shichang",
	"投资": "touzi", "金融": "jinrong", "保险": "baoxian",
	"医疗": "yiliao", "健康": "jiankang", "环境": "huanjing",
	"能源": "nengyuan", "交通": "jiaotong", "旅游": "lvyou",
	"体育": "tiyu", "娱乐": "yule", "游戏": "youxi",
	"新闻": "xinwen", "媒体": "meiti", "电影": "dianying",
	"音乐": "yinyue", "艺术": "yishu", "历史": "lishi",
	"文学": "wenxue", "科学": "kexue", "技术": "jishu",
	"数学": "shuxue", "物理": "wuli", "化学": "huaxue",
	"生物": "shengwu", "天文": "tianwen", "地理": "dili",
	"计算机": "jisuanji", "人工智能": "rengongzhineng",
	"机器学习": "jiqixuexi", "深度学习": "shenduxuexi",
	"数据分析": "shujufenxi", "软件工程": "ruanjiangongcheng",
}

// ConvertResult reports counts from RimeToMSPConverter.ConvertFile.
type ConvertResult struct {
	Total           int      `json:"total"`
	WithPinyin      int      `json:"with_pinyin"`
	AutoPinyin      int      `json:"auto_pinyin"`
	Unresolved      int      `json:"unresolved"`
	UnresolvedWords []string `json:"unresolved_words"`
}

// RimeToMSPConverter converts Rime dictionaries to Microsoft Pinyin TSV text.
type RimeToMSPConverter struct {
	PinyinMap map[string]string
}

// NewRimeToMSPConverter creates a RimeToMSPConverter preloaded with CommonPinyin.
func NewRimeToMSPConverter() *RimeToMSPConverter {
	m := make(map[string]string, len(commonPinyin))
	for k, v := range commonPinyin {
		m[k] = v
	}
	return &RimeToMSPConverter{PinyinMap: m}
}

// GetPinyin resolves pinyin for text without fabricating placeholder syllables.
func (c *RimeToMSPConverter) GetPinyin(text string) (string, bool) {
	if py, ok := c.PinyinMap[text]; ok {
		return py, true
	}
	var b strings.Builder
	for _, r := range text {
		py, ok := c.PinyinMap[string(r)]
		if !ok || py == "" {
			return "", false
		}
		b.WriteString(py)
	}
	if b.Len() == 0 {
		return "", false
	}
	return b.String(), true
}

// ConvertFile converts a Rime dict file to TSV (word\tpinyin), skipping unresolved entries.
func (c *RimeToMSPConverter) ConvertFile(rimeFile, outputFile string) (result ConvertResult, err error) {
	entries, err := ParseRimeDict(rimeFile)
	if err != nil {
		return ConvertResult{}, err
	}
	f, err := os.Create(outputFile)
	if err != nil {
		return ConvertResult{}, err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("关闭转换输出文件失败: %w", closeErr))
		}
	}()

	w := bufio.NewWriter(f)
	count := 0
	autoCount := 0
	var unresolved []string

	for _, e := range entries {
		py := e.Pinyin
		if py == "" {
			resolved, ok := c.GetPinyin(e.Text)
			if !ok {
				unresolved = append(unresolved, e.Text)
				continue
			}
			py = resolved
			autoCount++
		}
		py = strings.ReplaceAll(py, " ", "")
		if !format.IsValidPinyin(py) {
			unresolved = append(unresolved, e.Text)
			continue
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\n", e.Text, py); err != nil {
			return ConvertResult{}, err
		}
		count++
	}
	if err := w.Flush(); err != nil {
		return ConvertResult{}, err
	}

	preview := unresolved
	if len(preview) > 20 {
		preview = preview[:20]
	}
	return ConvertResult{
		Total:           count,
		WithPinyin:      count - autoCount,
		AutoPinyin:      autoCount,
		Unresolved:      len(unresolved),
		UnresolvedWords: preview,
	}, nil
}

// BidirectionalConverter wraps Rime <-> MSP conversions.
type BidirectionalConverter struct {
	R2M *RimeToMSPConverter
}

// NewBidirectionalConverter creates a BidirectionalConverter.
func NewBidirectionalConverter() *BidirectionalConverter {
	return &BidirectionalConverter{R2M: NewRimeToMSPConverter()}
}

// RimeToMSP converts Rime dict to MSP TSV text.
func (bc *BidirectionalConverter) RimeToMSP(rimeFile, outputFile string) (ConvertResult, error) {
	return bc.R2M.ConvertFile(rimeFile, outputFile)
}

// MSPToRime converts an mschxudp .dat file to Rime dict format.
func (bc *BidirectionalConverter) MSPToRime(mspFile, outputFile string, withPinyin bool) (int, error) {
	p := NewParser()
	if _, err := p.Load(mspFile, false); err != nil {
		return 0, err
	}
	entries := make([]RimeEntry, len(p.Entries))
	for i, e := range p.Entries {
		py := ""
		if withPinyin {
			py = e.Pinyin
		}
		entries[i] = RimeEntry{Text: e.Text, Pinyin: py}
	}
	return GenerateRimeDict(entries, outputFile, withPinyin)
}
