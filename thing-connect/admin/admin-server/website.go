package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"thing-connect/admin/publicsite"
	"thing-connect/internal/admin"
	"thing-connect/internal/boardcatalog"
	"thing-connect/internal/cataloghttp"
	"thing-connect/internal/config"
	"thing-connect/internal/sitebrand"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/weblanguage"
	"thing-connect/internal/webui"
)

// The website is optional, including on an Admin installation without business services.
func registerWebsite(r *gin.Engine, webDir, root string, db *sqlx.DB, configs *admin.ConfigService) (func(context.Context) error, error) {
	store := mysql.NewBoardCatalogStore(db)
	catalog := boardcatalog.New(store)
	cataloghttp.RegisterBoards(r, catalog)
	cataloghttp.RegisterBoardImages(r, filepath.Join(root, "var", "board-images"))
	if webDir == "" {
		return nil, nil //nolint:nilnil // An installation without the optional website has no refresh callback.
	}
	dir := filepath.Join(webDir, "website")
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil //nolint:nilnil // An installation without the optional website has no refresh callback.
	} else if err != nil {
		return nil, err
	}
	fallback := config.WebCfg{Site: sitebrand.DefaultConfig(), Language: weblanguage.DefaultConfig()}
	userConfig, err := config.LoadFile(filepath.Join(root, "user-server", "config.yaml"))
	if err == nil {
		fallback = userConfig.Web
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Print("官网无法读取用户服务的本地品牌及语言配置，使用默认值或已发布配置")
	}
	site, err := sitebrand.New(fallback.Site)
	if err != nil {
		return nil, err
	}
	language, err := weblanguage.New(fallback.Language)
	if err != nil {
		return nil, err
	}
	refreshConfig := func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		for _, entry := range []struct {
			key   string
			apply func([]byte, int64) error
		}{
			{"web.site", site.Apply}, {"web.language", language.Apply},
		} {
			raw, _, revision, err := configs.Resolved(ctx, "user-server", entry.key, "global", "")
			if err == nil {
				err = entry.apply(raw, revision)
			}
			if err != nil {
				log.Printf("官网配置 %s 暂时不可用，保留当前值", entry.key)
			}
		}
	}
	refreshConfig(context.Background())
	publicsite.ServePublished(r, filepath.Join(root, "www"))
	cataloghttp.RegisterSite(r, site)
	webui.Register(r, "/v1", language, "{}")
	publisher := &publicsite.Publisher{Root: websitePublishRoot(root), Source: dir, Site: site, Snapshot: store.Snapshot}
	return func(ctx context.Context) error {
		refreshConfig(ctx)
		ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		return publisher.Publish(ctx)
	}, nil
}

// Supervisor limits publication to a writable subtree behind a root-owned link.
func websitePublishRoot(root string) string {
	if target, err := os.Readlink(filepath.Join(root, "www")); err == nil && target == "public-site/www" {
		return filepath.Join(root, "public-site")
	}
	return root
}
