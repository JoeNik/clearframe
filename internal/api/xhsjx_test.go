package api

import "testing"

func TestXhsExtractURL(t *testing.T) {
	u, err := xhsExtractURL("81 某某发布了一篇小红书笔记，快来看吧！ 😆 http://xhslink.com/a/AbCd123，复制本条信息")
	if err != nil || u != "http://xhslink.com/a/AbCd123" {
		t.Fatalf("got %q %v", u, err)
	}
	if u, _ := xhsExtractURL("64b0c1d2e3f4a5b6c7d8e9f0"); u != "" {
		t.Fatalf("bare id should now error: %q", u)
	}
	if u, _ := xhsExtractURL("https://www.xiaohongshu.com/explore/64b0c1d2e3f4a5b6c7d8e9f0?xsec_token=abc&xsec_source=pc_search"); u != "https://www.xiaohongshu.com/discovery/item/64b0c1d2e3f4a5b6c7d8e9f0?xsec_token=abc&xsec_source=pc_search" {
		t.Fatalf("explore->discovery: %q", u)
	}
	if _, err := xhsExtractURL("hello"); err == nil {
		t.Fatal("want error")
	}
}

const xhsPCPage = `<html><script>window.a=1</script><script>window.__INITIAL_STATE__={"note":{"noteDetailMap":{"64b0c1d2e3f4a5b6c7d8e9f0":{"note":{"noteId":"64b0c1d2e3f4a5b6c7d8e9f0","type":"normal","title":"标题","desc":"描述","time":1735660800000,"user":{"nickname":"作者","userId":"u1"},"interactInfo":{"likedCount":"1.2万","commentCount":"10"},"tagList":[{"name":"旅行"}],"imageList":[{"urlDefault":"http://sns-webpic-qc.xhscdn.com/202412/abc/1040g00831/spectrum/tokenA!nd_dft_wlteh_webp_3"},{"fileId":"tokenB","stream":{"h264":[{"masterUrl":"http://v/live.mp4"}]}}],"extra":undefined,"m":new Map([])}}}}}</script></html>`

func TestXhsParsePC(t *testing.T) {
	note, err := xhsParseState(xhsPCPage, "64b0c1d2e3f4a5b6c7d8e9f0")
	if err != nil {
		t.Fatal(err)
	}
	d := xhsBuild(note)
	imgs := d["images"].([]string)
	if len(imgs) != 2 || imgs[0] != "https://sns-img-bd.xhscdn.com/1040g00831/spectrum/tokenA" || imgs[1] != "https://sns-img-bd.xhscdn.com/tokenB" {
		t.Fatalf("images %v", imgs)
	}
	if d["type"] != "live" || len(d["live_photo"].([]map[string]any)) != 1 {
		t.Fatalf("live %v", d["type"])
	}
	st := d["extra"].(map[string]any)["statistics"].(map[string]any)
	if st["digg_count"].(int64) != 12000 {
		t.Fatalf("likes %v", st["digg_count"])
	}
}

func TestXhsParseVideoMobile(t *testing.T) {
	page := `<script>window.__INITIAL_STATE__={"noteData":{"data":{"noteData":{"noteId":"x","type":"video","desc":"视频","imageList":[{"fileId":"c"}],"video":{"consumer":{"originVideoKey":"pre_post/k1"},"media":{"stream":{"h264":[{"height":720,"masterUrl":"http://v/720.mp4"},{"height":1080,"backupUrls":["http://v/1080.mp4"]}]}}}}}}};</script>`
	note, err := xhsParseState(page, "")
	if err != nil {
		t.Fatal(err)
	}
	d := xhsBuild(note)
	if d["type"] != "video" || d["url"] != "https://sns-video-bd.xhscdn.com/pre_post/k1" || d["cover"] != "https://sns-img-bd.xhscdn.com/c" {
		t.Fatalf("video %v %v", d["url"], d["cover"])
	}
	if b := d["video_backup"].([]map[string]any); len(b) != 2 || b[0]["url"] != "http://v/1080.mp4" {
		t.Fatalf("backup %v", b)
	}
}

// 真实 discovery 页（游客可达）同构：mediaV2 是转义 JSON 字符串，视频地址主要来自 originVideoKey
func TestXhsParseDiscoveryRealShape(t *testing.T) {
	page := `<script>window.__INITIAL_STATE__={"global":{},"noteData":{"data":{"noteData":{"noteId":"6b159083000000000f02a559","type":"video","title":"","desc":"发布会现场","user":{"nickName":"西瓜大仙","userId":"u9","avatar":"http://a"},"interactInfo":{"likedCount":"5,132","commentCount":"305","shareCount":"1,194","collectedCount":"525"},"imageList":[{"fileId":"1040g008328eo1uhjn8004a6dnl9cl0lollq4sb8","livePhoto":false,"stream":{}}],"video":{"mediaV2":"{\"video\":{\"media\":{\"stream\":{\"h264\":[{\"master_url\":\"http://v/m.mp4\",\"height\":720}]}}},\"video_id\":\"138\"}","media":{"stream":{}},"consumer":{"originVideoKey":"pre_post/1040g2t0328eo1uhj76e04a6dnl9cl0loj9v19eg"},"capa":{"duration":83}},"poi":{"name":"广东奥林匹克体育中心"},"tagList":[{"name":"奥运"}]}}}};</script>`
	note, err := xhsParseState(page, "")
	if err != nil {
		t.Fatal(err)
	}
	d := xhsBuild(note)
	if d["type"] != "video" || d["url"] != "https://sns-video-bd.xhscdn.com/pre_post/1040g2t0328eo1uhj76e04a6dnl9cl0loj9v19eg" {
		t.Fatalf("video %v", d["url"])
	}
	if d["duration"].(int64) != 83 {
		t.Fatalf("duration %v", d["duration"])
	}
	st := d["extra"].(map[string]any)["statistics"].(map[string]any)
	if st["digg_count"].(int64) != 5132 || st["comment_count"].(int64) != 305 {
		t.Fatalf("stats %v", st)
	}
	if d["cover"] != "https://sns-img-bd.xhscdn.com/1040g008328eo1uhjn8004a6dnl9cl0lollq4sb8" {
		t.Fatalf("cover %v", d["cover"])
	}
}
