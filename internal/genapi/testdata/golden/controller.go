package product

import (
	"github.com/gin-gonic/gin"
	"github.com/gomooth/utils/valutil"

	svc "server-api/modules/order/internal/service/user/product"
	"server-api/shared/lang"
)

// Controller 商品管理（域包薄层：参数解析与响应封装）。
type Controller struct {
}

func (c *Controller) Paginate(ctx *gin.Context) {
	rru := lang.NewResponse(ctx, true)

	var in svc.PaginateRequest
	if err := ctx.ShouldBindQuery(&in); nil != err {
		rru.WithError(err)
		return
	}

	records, total, err := new(svc.Service).Paginate(ctx.Request.Context(), &in)
	if nil != err {
		rru.WithError(err)
		return
	}

	rru.ListWithPagination(total, records)
}

func (c *Controller) Create(ctx *gin.Context) {
	rru := lang.NewResponse(ctx, true)

	var in svc.CreateRequest
	if err := ctx.ShouldBindJSON(&in); nil != err {
		rru.WithError(err)
		return
	}

	if err := in.Validate(); nil != err {
		rru.WithError(err)
		return
	}

	entity, err := new(svc.Service).Create(ctx.Request.Context(), &in)
	if nil != err {
		rru.WithError(err)
		return
	}

	rru.Post(entity)
}

func (c *Controller) Detail(ctx *gin.Context) {
	rru := lang.NewResponse(ctx, true)

	id := valutil.Int(ctx.Param("id"))

	entity, err := new(svc.Service).First(ctx.Request.Context(), uint(id))
	if nil != err {
		rru.WithError(err)
		return
	}

	rru.Retrieve(entity)
}

func (c *Controller) Modify(ctx *gin.Context) {
	rru := lang.NewResponse(ctx, true)

	id := valutil.Int(ctx.Param("id"))

	var in svc.ModifyRequest
	if err := ctx.ShouldBindJSON(&in); nil != err {
		rru.WithError(err)
		return
	}

	if err := in.Validate(); nil != err {
		rru.WithError(err)
		return
	}

	entity, err := new(svc.Service).Modify(ctx.Request.Context(), uint(id), &in)
	if nil != err {
		rru.WithError(err)
		return
	}

	rru.Post(entity)
}

func (c *Controller) Delete(ctx *gin.Context) {
	rru := lang.NewResponse(ctx, true)

	id := valutil.Int(ctx.Param("id"))

	if err := new(svc.Service).Delete(ctx.Request.Context(), uint(id)); nil != err {
		rru.WithError(err)
		return
	}

	rru.Delete(nil)
}
