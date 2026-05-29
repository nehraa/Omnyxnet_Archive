// DreamMapScreen.kt — Dream Map 3D Renderer (Jetpack Compose + OpenGL)
//
// Implements Requirement 10: Dynamic Dream Map Visualization on Android.
// Uses a GLSurfaceView wrapped in AndroidView for 3D rendering.

package com.omnyxnet.comms.ui.screens

import android.content.Context
import android.opengl.GLES20
import android.opengl.GLSurfaceView
import android.opengl.Matrix
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import com.omnyxnet.comms.models.DreamMapEvent
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.nio.FloatBuffer
import javax.microedition.khronos.egl.EGLConfig
import javax.microedition.khronos.opengles.GL10
import kotlin.math.*

// MARK: - DreamMapScreen
@Composable
fun DreamMapScreen(
    sentimentScore: Float,
    events: List<DreamMapEvent>,
    modifier: Modifier = Modifier
) {
    val rendererState = remember { DreamMapRendererState() }
    LaunchedEffect(sentimentScore) { rendererState.updateSentiment(sentimentScore) }
    LaunchedEffect(events)       { rendererState.updateEvents(events) }

    AndroidView(
        factory = { ctx ->
            DreamMapGLView(ctx, rendererState)
        },
        modifier = modifier.fillMaxSize()
    )
}

// ─────────────────────────────────────────────────────────────────────────────
// Renderer State (thread-safe)
// ─────────────────────────────────────────────────────────────────────────────

class DreamMapRendererState {
    @Volatile var sentimentScore: Float = 0f
    @Volatile var events: List<DreamMapEvent> = emptyList()

    fun updateSentiment(score: Float) { sentimentScore = score }
    fun updateEvents(evs: List<DreamMapEvent>) { events = evs }

    fun terrainColor(): FloatArray {
        return when {
            sentimentScore > 0.7f  -> floatArrayOf(0.6f, 0.8f, 1.0f, 1f)  // Celestial
            sentimentScore > 0.3f  -> floatArrayOf(0.2f, 0.7f, 0.3f, 1f)  // Forest
            sentimentScore > -0.1f -> floatArrayOf(0.6f, 0.6f, 0.5f, 1f)  // Neutral
            sentimentScore > -0.5f -> floatArrayOf(0.5f, 0.4f, 0.3f, 1f)  // Wasteland
            else                   -> floatArrayOf(0.9f, 0.2f, 0.1f, 1f)  // Volcanic
        }
    }
}

// ─────────────────────────────────────────────────────────────────────────────
// GLSurfaceView
// ─────────────────────────────────────────────────────────────────────────────

class DreamMapGLView(context: Context, state: DreamMapRendererState) : GLSurfaceView(context) {
    init {
        setEGLContextClientVersion(2)
        val renderer = DreamMapRenderer(state)
        setRenderer(renderer)
        renderMode = RENDERMODE_CONTINUOUSLY
    }
}

// ─────────────────────────────────────────────────────────────────────────────
// OpenGL ES 2.0 Renderer
// ─────────────────────────────────────────────────────────────────────────────

class DreamMapRenderer(private val state: DreamMapRendererState) : GLSurfaceView.Renderer {
    private val gridSize = 32
    private var vertexBuffer: FloatBuffer? = null
    private var indexBuffer: java.nio.ShortBuffer? = null
    private var shaderProgram: Int = 0
    private val mvpMatrix  = FloatArray(16)
    private val projMatrix = FloatArray(16)
    private val viewMatrix = FloatArray(16)
    private val modelMatrix= FloatArray(16)

    override fun onSurfaceCreated(gl: GL10?, config: EGLConfig?) {
        GLES20.glClearColor(0f, 0f, 0.05f, 1f)
        GLES20.glEnable(GLES20.GL_DEPTH_TEST)
        shaderProgram = buildShaderProgram()
        buildTerrainBuffers()
    }

    override fun onSurfaceChanged(gl: GL10?, width: Int, height: Int) {
        GLES20.glViewport(0, 0, width, height)
        val ratio = width.toFloat() / height
        Matrix.frustumM(projMatrix, 0, -ratio, ratio, -1f, 1f, 3f, 30f)
    }

    override fun onDrawFrame(gl: GL10?) {
        GLES20.glClear(GLES20.GL_COLOR_BUFFER_BIT or GLES20.GL_DEPTH_BUFFER_BIT)

        // Camera looking down at the terrain from slightly above.
        Matrix.setLookAtM(viewMatrix, 0, 0f, 8f, 10f, 0f, 0f, 0f, 0f, 1f, 0f)
        Matrix.setIdentityM(modelMatrix, 0)

        val temp = FloatArray(16)
        Matrix.multiplyMM(temp, 0, projMatrix, 0, viewMatrix, 0)
        Matrix.multiplyMM(mvpMatrix, 0, temp, 0, modelMatrix, 0)

        // Rebuild terrain with current sentiment.
        buildTerrainBuffers()

        val color = state.terrainColor()

        GLES20.glUseProgram(shaderProgram)
        val mvpHandle = GLES20.glGetUniformLocation(shaderProgram, "uMVPMatrix")
        GLES20.glUniformMatrix4fv(mvpHandle, 1, false, mvpMatrix, 0)

        val colorHandle = GLES20.glGetUniformLocation(shaderProgram, "uColor")
        GLES20.glUniform4fv(colorHandle, 1, color, 0)

        val posHandle = GLES20.glGetAttribLocation(shaderProgram, "aPosition")
        GLES20.glEnableVertexAttribArray(posHandle)
        GLES20.glVertexAttribPointer(posHandle, 3, GLES20.GL_FLOAT, false, 12, vertexBuffer)

        val indexBuf = indexBuffer ?: return
        GLES20.glDrawElements(
            GLES20.GL_TRIANGLES,
            indexBuf.limit(),
            GLES20.GL_UNSIGNED_SHORT,
            indexBuf
        )
        GLES20.glDisableVertexAttribArray(posHandle)
    }

    private fun buildTerrainBuffers() {
        val sentiment = state.sentimentScore
        val verts = FloatArray(gridSize * gridSize * 3)
        var vi = 0
        for (row in 0 until gridSize) {
            for (col in 0 until gridSize) {
                val x = (col - gridSize / 2) * 0.5f
                val z = (row - gridSize / 2) * 0.5f
                val fr = row.toFloat() / gridSize
                val fc = col.toFloat() / gridSize
                var y = sin(fr * 6.28f) * 0.5f + cos(fc * 6.28f) * 0.5f
                y *= 1f + abs(sentiment) * 2f
                if (sentiment < 0f) y = -abs(y)
                verts[vi++] = x; verts[vi++] = y; verts[vi++] = z
            }
        }
        vertexBuffer = ByteBuffer.allocateDirect(verts.size * 4)
            .order(ByteOrder.nativeOrder()).asFloatBuffer()
            .apply { put(verts); position(0) }

        val totalTris = (gridSize - 1) * (gridSize - 1) * 6
        val idx = ShortArray(totalTris)
        var ii = 0
        for (row in 0 until gridSize - 1) {
            for (col in 0 until gridSize - 1) {
                val tl = (row * gridSize + col).toShort()
                val tr = (tl + 1).toShort()
                val bl = (tl + gridSize).toShort()
                val br = (bl + 1).toShort()
                idx[ii++]=tl; idx[ii++]=bl; idx[ii++]=tr
                idx[ii++]=tr; idx[ii++]=bl; idx[ii++]=br
            }
        }
        indexBuffer = ByteBuffer.allocateDirect(idx.size * 2)
            .order(ByteOrder.nativeOrder()).asShortBuffer()
            .apply { put(idx); position(0) }
    }

    private fun buildShaderProgram(): Int {
        val vs = """
            attribute vec4 aPosition;
            uniform mat4 uMVPMatrix;
            void main() { gl_Position = uMVPMatrix * aPosition; }
        """.trimIndent()
        val fs = """
            precision mediump float;
            uniform vec4 uColor;
            void main() { gl_FragColor = uColor; }
        """.trimIndent()
        fun compile(type: Int, src: String): Int {
            val shader = GLES20.glCreateShader(type)
            GLES20.glShaderSource(shader, src)
            GLES20.glCompileShader(shader)
            return shader
        }
        val program = GLES20.glCreateProgram()
        GLES20.glAttachShader(program, compile(GLES20.GL_VERTEX_SHADER, vs))
        GLES20.glAttachShader(program, compile(GLES20.GL_FRAGMENT_SHADER, fs))
        GLES20.glLinkProgram(program)
        return program
    }
}
