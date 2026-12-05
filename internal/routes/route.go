package routes

import (
	"github.com/fazanurfaizi/go-rest-template/internal/auth"
	"github.com/fazanurfaizi/go-rest-template/internal/contracts"
	"go.uber.org/fx"
)

var RouteModule = fx.Options(
	auth.AuthRoute,
	fx.Provide(
		fx.Annotate(
			NewRoutes,
			fx.ParamTags(`group:"routes"`),
		),
	),
)

type Routes []contracts.Route

// type RouteParams struct {
// 	fx.In
// 	Routes []contracts.Route `group:"routes"`
// }

func NewRoutes(routes []contracts.Route) Routes {
	return Routes(routes)
}

func (routes Routes) Setup() {
	for _, route := range routes {
		route.Setup()
	}
}
