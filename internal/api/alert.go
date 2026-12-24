package api

import (
	"github.com/gin-gonic/gin"
)

func (s *Server) listAlerts(c *gin.Context) {
	status := c.Query("status")
	if status == "" && c.Query("all") == "true" {
		status = "all"
	}
	list, err := s.app.ListAlerts(status, c.Query("source"), c.Query("level"), c.Query("keyword"))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, list)
}

func (s *Server) alertSummary(c *gin.Context) {
	sum, err := s.app.AlertSummary()
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, sum)
}

func (s *Server) getAlert(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	alert, err := s.app.GetAlert(id)
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, alert)
}

func (s *Server) markAlertRead(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	alert, err := s.app.MarkAlertRead(id, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, alert)
}

func (s *Server) markAlertResolved(c *gin.Context) {
	id, okk := idParam(c, "id")
	if !okk {
		return
	}
	alert, err := s.app.MarkAlertResolved(id, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, alert)
}

type alertIDsInput struct {
	IDs []uint `json:"ids"`
}

func (s *Server) markAlertsRead(c *gin.Context) {
	var in alertIDsInput
	if !bind(c, &in) {
		return
	}
	n, err := s.app.MarkAlertsRead(in.IDs, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, gin.H{"updated": n})
}

func (s *Server) resolveAlerts(c *gin.Context) {
	var in alertIDsInput
	if !bind(c, &in) {
		return
	}
	n, err := s.app.MarkAlertsResolved(in.IDs, actor(c))
	if err != nil {
		failErr(c, err)
		return
	}
	ok(c, gin.H{"updated": n})
}
