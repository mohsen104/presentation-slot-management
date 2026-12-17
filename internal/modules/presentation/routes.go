package presentation

import "github.com/gin-gonic/gin"

func RegisterRoutes(api gin.IRouter, h *Handler, authenticate gin.HandlerFunc) {
	r := api.Group("", authenticate)
	r.GET("/presentation-rounds", h.ListRounds)
	r.GET("/presentation-rounds/:id", h.GetRound)
	r.POST("/presentation-rounds", h.CreateRound)
	r.PATCH("/presentation-rounds/:id", h.EditRound)
	r.POST("/presentation-rounds/:id/publish", h.PublishRound)
	r.GET("/presentation-rooms", h.ListRooms)
	r.POST("/presentation-rooms", h.CreateRoom)
	r.GET("/presentation-rounds/:id/slots", h.ListSlots)
	r.POST("/presentation-rounds/:id/slots", h.CreateSlot)
	r.POST("/presentation-rounds/:id/slots/generate", h.GenerateSlots)
	r.PATCH("/presentation-slots/:id", h.EditSlot)
	r.POST("/presentation-slots/:id/cancel", h.CancelSlot)
	r.POST("/presentation-slots/:id/bookings", h.Book)
	r.GET("/me/presentation-bookings", h.MyBookings)
	r.POST("/presentation-bookings/:id/cancel", h.CancelBooking)
	r.POST("/presentation-bookings/:id/reschedule", h.MoveBooking)
	r.POST("/presentation-slots/:id/waitlist", h.JoinWaitlist)
	r.GET("/me/presentation-waitlist", h.MyWaitlist)
	r.DELETE("/presentation-waitlist/:id", h.LeaveWaitlist)
	r.GET("/presentation-rounds/:id/bookings", h.RoundBookings)
	r.GET("/presentation-slots/:id/waitlist", h.SlotWaitlist)
	r.GET("/presentation-rounds/:id/events", h.RoundEvents)
}
