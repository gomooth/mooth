package cache

import (
	"context"
	"sync"
	"time"

	"github.com/eko/gocache/lib/v4/cache"
	"github.com/gomooth/framework/dbcache"
	"github.com/gomooth/framework/dbquery"
	"github.com/gomooth/xerror"

	"server-api/internal/global"
	"server-api/modules/order/internal/dao"
	"server-api/modules/order/internal/filter"
	"server-api/modules/order/internal/model"
)

type ITagCache interface {
	Paginate(ctx context.Context, opt dbquery.IQuery[filter.Tag]) ([]*model.Tag, uint, error)
	First(ctx context.Context, id uint) (*model.Tag, error)
	Clear(ctx context.Context) error
}

type tagCache struct {
	name string
}

func NewTagCache() ITagCache {
	return &tagCache{
		name: "tags",
	}
}

func (s *tagCache) getCacher() (dbcache.IDBCache[model.Tag, filter.Tag], error) {
	cacheManager, err := global.StringCacheManager()
	if err != nil {
		return nil, err
	}

	return s.cacherFor(cacheManager), nil
}

// 缓存实例单槽记忆：构造含反射与链路 tracer 分配，不在请求热路径重复；
// 缓存管理器启动期装配后进程内恒定，以实例指针判别，命名空间或管理器
// 变了才重建。同包每张表的缓存文件各有一槽，变量名带表的结构体名前缀。
var (
	tagCacherMu      sync.Mutex
	tagCacherName    string
	tagCacherManager *cache.Cache[string]
	tagCacherInst    dbcache.IDBCache[model.Tag, filter.Tag]
)

// cacherFor 返回（命名空间，缓存管理器实例）对应的缓存实例：命中记忆则
// 复用，未记忆或任一要素变化才重建并记忆。
func (s *tagCache) cacherFor(manager *cache.Cache[string]) dbcache.IDBCache[model.Tag, filter.Tag] {
	tagCacherMu.Lock()
	defer tagCacherMu.Unlock()

	if tagCacherInst == nil || tagCacherName != s.name || tagCacherManager != manager {
		tagCacherInst = dbcache.New[model.Tag, filter.Tag](
			s.name,
			manager,
			dbcache.WithExpiration(time.Hour),
		)
		tagCacherName = s.name
		tagCacherManager = manager
	}
	return tagCacherInst
}

func (s *tagCache) Paginate(ctx context.Context, opt dbquery.IQuery[filter.Tag]) ([]*model.Tag, uint, error) {
	cacher, err := s.getCacher()
	if err != nil {
		return nil, 0, err
	}
	return cacher.Paginate(ctx, opt, func(ctx context.Context) ([]*model.Tag, uint, error) {
		return dao.NewTag().Paginate(ctx, opt)
	})
}

func (s *tagCache) First(ctx context.Context, id uint) (*model.Tag, error) {
	if id == 0 {
		return nil, xerror.New("id error")
	}
	cacher, err := s.getCacher()
	if err != nil {
		return nil, err
	}
	return cacher.First(ctx, id, func(ctx context.Context) (*model.Tag, error) {
		return dao.NewTag().First(ctx, id)
	})
}

func (s *tagCache) Clear(ctx context.Context) error {
	cacher, err := s.getCacher()
	if err != nil {
		return err
	}
	return cacher.Clear(ctx)
}
