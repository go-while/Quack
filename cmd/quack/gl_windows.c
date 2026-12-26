// Windows exports only GL 1.1. Resolve the newer entry points after SDL
// makes this window's context current. No loader library is shipped.
#define SDL_MAIN_HANDLED
#include <SDL3/SDL.h>
#include <GL/gl.h>
#include <SDL3/SDL_opengl_glext.h>

#define FUNCTIONS(X) \
 X(GLuint, CreateProgram, (void), ()) \
 X(GLuint, CreateShader, (GLenum t), (t)) \
 X(void, ShaderSource, (GLuint s, GLsizei n, const GLchar *const *p, const GLint *l), (s,n,p,l)) \
 X(void, CompileShader, (GLuint s), (s)) \
 X(void, GetShaderiv, (GLuint s, GLenum k, GLint *v), (s,k,v)) \
 X(void, GetShaderInfoLog, (GLuint s, GLsizei n, GLsizei *l, GLchar *v), (s,n,l,v)) \
 X(void, AttachShader, (GLuint p, GLuint s), (p,s)) \
 X(void, DeleteShader, (GLuint s), (s)) \
 X(void, DeleteProgram, (GLuint p), (p)) \
 X(void, LinkProgram, (GLuint p), (p)) \
 X(void, GetProgramiv, (GLuint p, GLenum k, GLint *v), (p,k,v)) \
 X(void, UseProgram, (GLuint p), (p)) \
 X(GLint, GetUniformLocation, (GLuint p, const GLchar *k), (p,k)) \
 X(void, Uniform1i, (GLint l, GLint v), (l,v)) \
 X(void, Uniform1f, (GLint l, GLfloat v), (l,v)) \
 X(void, Uniform2f, (GLint l, GLfloat x, GLfloat y), (l,x,y)) \
 X(void, Uniform4f, (GLint l, GLfloat x, GLfloat y, GLfloat z, GLfloat w), (l,x,y,z,w)) \
 X(void, GenVertexArrays, (GLsizei n, GLuint *a), (n,a)) \
 X(void, BindVertexArray, (GLuint a), (a)) \
 X(void, GenBuffers, (GLsizei n, GLuint *a), (n,a)) \
 X(void, DeleteBuffers, (GLsizei n, const GLuint *a), (n,a)) \
 X(void, BindBuffer, (GLenum t, GLuint b), (t,b)) \
 X(void, BufferData, (GLenum t, GLsizeiptr s, const void *d, GLenum u), (t,s,d,u)) \
 X(void, VertexAttribPointer, (GLuint i, GLint n, GLenum t, GLboolean b, GLsizei s, const void *d), (i,n,t,b,s,d)) \
 X(void, VertexAttribIPointer, (GLuint i, GLint n, GLenum t, GLsizei s, const void *d), (i,n,t,s,d)) \
 X(void, EnableVertexAttribArray, (GLuint i), (i)) \
 X(void, VertexAttribDivisor, (GLuint i, GLuint d), (i,d)) \
 X(void, ActiveTexture, (GLenum t), (t)) \
 X(void, GenFramebuffers, (GLsizei n, GLuint *a), (n,a)) \
 X(void, BindFramebuffer, (GLenum t, GLuint f), (t,f)) \
 X(void, DeleteFramebuffers, (GLsizei n, const GLuint *a), (n,a)) \
 X(GLenum, CheckFramebufferStatus, (GLenum t), (t)) \
 X(void, GenRenderbuffers, (GLsizei n, GLuint *a), (n,a)) \
 X(void, BindRenderbuffer, (GLenum t, GLuint r), (t,r)) \
 X(void, DeleteRenderbuffers, (GLsizei n, const GLuint *a), (n,a)) \
 X(void, RenderbufferStorage, (GLenum t, GLenum f, GLsizei w, GLsizei h), (t,f,w,h)) \
 X(void, FramebufferRenderbuffer, (GLenum t, GLenum a, GLenum rt, GLuint r), (t,a,rt,r)) \
 X(void, BlitFramebuffer, (GLint x, GLint y, GLint w, GLint h, GLint u, GLint v, GLint a, GLint b, GLbitfield m, GLenum f), (x,y,w,h,u,v,a,b,m,f)) \
 X(void, DrawArraysInstanced, (GLenum m, GLint f, GLsizei n, GLsizei c), (m,f,n,c))

#define WRAP(result, name, args, call) \
 static result (APIENTRY *p##name) args; \
 result APIENTRY gl##name args {return p##name call;}
FUNCTIONS(WRAP)

const char *quackLoadOpenGL(void) {
#define LOAD(result, name, args, call) \
 p##name = (result (APIENTRY *) args)SDL_GL_GetProcAddress("gl" #name); \
 if (!p##name) return "gl" #name;
 FUNCTIONS(LOAD)
 return NULL;
}
