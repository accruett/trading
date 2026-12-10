package assistant

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/user/auth"
)

// handler serves the Assistant to logged-in users.
type handler struct {
	assistant *Assistant
}

// RegisterRoutes adds the Assistant's endpoint to the authed /api/v1 group.
func RegisterRoutes(authed *gin.RouterGroup, assistant *Assistant) {
	h := &handler{assistant: assistant}
	authed.POST("/ai/ask", h.ask)
}

// askRequest is the body of POST /ai/ask.
type askRequest struct {
	Question string `json:"question"`
}

// askResponse is the Assistant's whole answer.
type askResponse struct {
	Answer string `json:"answer"`
}

// ask answers one question in a new conversation, as the logged-in user.
// POST /api/v1/ai/ask {"question": "..."}
func (h *handler) ask(c *gin.Context) {
	var req askRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON body"})
		return
	}
	question := strings.TrimSpace(req.Question)
	if question == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "question is required"})
		return
	}

	answer, err := h.assistant.Ask(c.Request.Context(), auth.CurrentUser(c).ID, question)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "the assistant could not answer"})
		return
	}
	c.JSON(http.StatusOK, askResponse{Answer: answer})
}
