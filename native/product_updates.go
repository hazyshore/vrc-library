package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

type productHTTPStatus int

func (status productHTTPStatus) Error() string { return fmt.Sprintf("商店返回 HTTP %d", status) }
func (status productHTTPStatus) gone() bool {
	return status == http.StatusNotFound || status == http.StatusGone
}

func productCover(c sourceCandidate) string {
	if d := c.Details; d != nil && len(d.Images) > 0 && productImage(d.Images[0]) != "" {
		return d.Images[0]
	}
	if productImage(c.Thumb) != "" {
		return c.Thumb
	}
	if d := c.Details; d != nil && d.Body != nil && len(d.Body.Images) > 0 {
		return productImage(d.Body.Images[0])
	}
	return ""
}

func productChanges(old, fresh sourceCandidate) string {
	a, b := old.Details, fresh.Details
	if a == nil || b == nil {
		return ""
	}
	var changes []string
	if a.Gone {
		changes = append(changes, "商品页已恢复")
	}
	if old.Name != fresh.Name {
		changes = append(changes, "商品名")
	}
	if a.Price != b.Price {
		changes = append(changes, "价格")
	}
	if a.Desc != b.Desc || (a.Body != nil && b.Body != nil && !reflect.DeepEqual(a.Body.Nodes, b.Body.Nodes)) {
		changes = append(changes, "介绍")
	}
	if old.Thumb != fresh.Thumb || !slices.Equal(a.Images, b.Images) || !slices.Equal(bodyImages(a), bodyImages(b)) {
		changes = append(changes, "图片")
	}
	if !slices.Equal(a.Tags, b.Tags) {
		changes = append(changes, "标签")
	}
	return strings.Join(changes, "、")
}
func bodyImages(d *productDetails) []string {
	if d.Body != nil {
		return d.Body.Images
	}
	return nil
}

func updateProductChange(old sourceCandidate, fresh *sourceCandidate) {
	d := fresh.Details
	if d == nil {
		return
	}
	d.Gone = false
	if old.Details == nil {
		return
	}
	d.ChangedAt, d.ChangeNote = old.Details.ChangedAt, old.Details.ChangeNote
	if change := productChanges(old, *fresh); change != "" {
		d.ChangedAt = max(time.Now().Unix(), old.Details.ChangedAt+1)
		d.ChangeNote = change
	}
}

func productUpdateKey(item *Item) string {
	if item.Booth != "" {
		return item.Booth
	}
	if item.Source != nil {
		return "store:" + item.Source.ID
	}
	return ""
}
func (lib *library) externalUpdate(item *Item) *updateRef {
	c := item.Source
	if c == nil || c.Details == nil || c.Details.Gone {
		return nil
	}
	d := c.Details
	var u *updateRef
	names := []string{item.Title}
	for _, f := range item.Files {
		names = append(names, f.Name)
	}
	local, remote := maxVersion(names...), maxVersion(c.Name, d.Desc)
	if d.ChangeNote != "" {
		u = &updateRef{Note: "商品页变化：" + d.ChangeNote + "（" + time.Unix(d.ChangedAt, 0).Format("2006-01-02") + " 发现）", Sig: "c" + strconv.FormatInt(d.ChangedAt, 10)}
	} else if local != "" && remote != "" && compareVersions(remote, local) > 0 {
		u = &updateRef{Note: "商店版本 v" + remote + "，本地版本 v" + local, Local: local, Remote: remote, Sig: "v" + remote}
	}
	if u != nil && lib.settings.IgnoredUpdates[productUpdateKey(item)] == u.Sig {
		return nil
	}
	return u
}

// 网络请求在锁外进行。提交前核对绑定及旧资料版本，避免迟到的响应覆盖手动刷新。
func (lib *library) checkExternalProduct(ctx context.Context, t archiveTarget) error {
	fresh, notice, err := resolveProduct(ctx, t.source.URL, t.source.Evidence)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if fresh.Details == nil && (!fresh.gone || t.source.Details == nil) {
		return errors.New(firstNonEmpty(notice, "商品页暂时无法读取"))
	}
	err = lib.updateSources(func(rows map[string]sourceReview, _ *settings) error {
		item := lib.item(t.id)
		if item == nil || item.Booth != "" || bindKey(item) != t.key {
			return errSourceSkip
		}
		rev := rows[t.key]
		if rev.Confirmed != t.source.ID || ctx.Err() != nil {
			return errSourceSkip
		}
		for i, old := range rev.Candidates {
			if old.ID != rev.Confirmed || old.Rejected || old.Details != t.source.Details {
				continue
			}
			if fresh.gone {
				d := *old.Details
				d.Gone = true
				d.Fetched = time.Now().Unix()
				rev.Candidates[i].Details = &d
			} else {
				rev.Candidates[i] = mergeProduct(old, fresh)
			}
			rev.Updated = time.Now().UnixMilli()
			rows[t.key] = rev
			return nil
		}
		return errSourceSkip
	})
	if err == nil {
		lib.buildUpdates()
		lib.buildTagIndex()
	}
	return err
}
